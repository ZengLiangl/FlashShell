package mcp

import (
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func newTestServer() *mcpsdk.Server {
	return mcpsdk.NewServer(&mcpsdk.Implementation{Name: "flashshell-test", Version: "test"}, nil)
}

func TestToolCatalogMatchesPolicy(t *testing.T) {
	if len(toolDescriptions) == 0 {
		s := &Service{}
		s.mcp = newTestServer()
		s.registerTools()
	}
	if len(toolDescriptions) != len(toolKinds) {
		t.Fatalf("已注册工具 %d 个，策略表 %d 个", len(toolDescriptions), len(toolKinds))
	}
	for name := range toolDescriptions {
		if _, ok := toolKinds[name]; !ok {
			t.Errorf("工具 %s 没有策略分类", name)
		}
	}
	for name := range toolKinds {
		if _, ok := toolDescriptions[name]; !ok {
			t.Errorf("策略表有 %s，但没有注册", name)
		}
	}
}
