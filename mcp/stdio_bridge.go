package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

var errDesktopMCPOffline = errors.New("桌面 MCP 未在运行")

// proxyStdioToDesktop 把当前 stdio 会话原样转到桌面进程的 Streamable HTTP。
// 没开桌面服务、或没有 Token 时返回 errDesktopMCPOffline，调用方再本地起服务。
func proxyStdioToDesktop() error {
	endpoint, ok := desktopMCPEndpoint()
	if !ok {
		return errDesktopMCPOffline
	}
	token := strings.TrimSpace(os.Getenv("FLASHSHELL_TOKEN"))
	if token == "" {
		return errDesktopMCPOffline
	}
	ctx := context.Background()
	remote, err := (&mcpsdk.StreamableClientTransport{
		Endpoint:             endpoint,
		HTTPClient:           &http.Client{Transport: bearerTransport{token: token, base: http.DefaultTransport}},
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}).Connect(ctx)
	if err != nil {
		return err
	}
	defer remote.Close()

	local, err := (&mcpsdk.StdioTransport{}).Connect(ctx)
	if err != nil {
		return err
	}
	defer local.Close()

	_, _ = fmt.Fprintln(os.Stderr, "stdio 已转到桌面 FlashShell MCP（审批与 SSH 连接跟应用同一进程）")
	errc := make(chan error, 2)
	go func() { errc <- copyMCP(ctx, local, remote) }()
	go func() { errc <- copyMCP(ctx, remote, local) }()
	err = <-errc
	_ = local.Close()
	_ = remote.Close()
	<-errc
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, mcpsdk.ErrConnectionClosed) {
		return nil
	}
	return err
}

func copyMCP(ctx context.Context, from, to mcpsdk.Connection) error {
	for {
		msg, err := from.Read(ctx)
		if err != nil {
			return err
		}
		if err := to.Write(ctx, msg); err != nil {
			return err
		}
	}
}

func desktopMCPEndpoint() (string, bool) {
	if !warnDesktopHTTP() {
		return "", false
	}
	root, err := homeDir()
	if err != nil {
		return "", false
	}
	b, err := os.ReadFile(join(root, runtimeFile))
	if err != nil {
		return "", false
	}
	var info struct {
		HTTPURL string `json:"httpUrl"`
		Port    int    `json:"port"`
	}
	if json.Unmarshal(b, &info) != nil {
		return "", false
	}
	url := strings.TrimSpace(info.HTTPURL)
	if url == "" && info.Port > 0 {
		url = fmt.Sprintf("http://127.0.0.1:%d/mcp", info.Port)
	}
	if url == "" {
		return "", false
	}
	return url, true
}

type bearerTransport struct {
	token string
	base  http.RoundTripper
}

func (b bearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	cloned.Header = req.Header.Clone()
	cloned.Header.Set("Authorization", "Bearer "+b.token)
	base := b.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(cloned)
}
