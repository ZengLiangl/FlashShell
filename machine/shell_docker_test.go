package machine

import (
	"testing"
)

func TestIsDockerContainerID(t *testing.T) {
	valid := []string{
		"3e6ef24e3a12", "3e6ef24e3a12abcd", "3E6EF24E3A12ABCDEF",
	}
	invalid := []string{
		"", "abc", "3e6ef24e3", "n8n", "3e6ef24e3a1z", "name with space",
		"3e6ef24e3a12;rm", "3e6ef24e3a12&&echo",
	}
	for _, id := range valid {
		if !IsDockerContainerID(id) {
			t.Fatalf("expected valid: %q", id)
		}
	}
	for _, id := range invalid {
		if IsDockerContainerID(id) {
			t.Fatalf("expected invalid: %q", id)
		}
	}
}

func TestParseDockerBytes(t *testing.T) {
	cases := map[string]uint64{
		"0":        0,
		"10B":      10,
		"1KB":      1000,
		"1.5MB":    1500000,
		"1GB":      1000 * 1000 * 1000,
		"1KiB":     1024,
		"353.6MiB": 353 * 1024 * 1024, // 只取整数量级即可
		"1GiB":     1024 * 1024 * 1024,
		"800kB":    800000,
	}
	for in, want := range cases {
		got := parseDockerBytes(in)
		// 浮点乘法的整数量级校验：允许 1% 误差，只验证单位方向正确
		if want == 0 {
			if got != 0 {
				t.Fatalf("parseDockerBytes(%q)=%d want 0", in, got)
			}
			continue
		}
		if got < want-want/100 || got > want+want/100 {
			t.Fatalf("parseDockerBytes(%q)=%d want ~%d", in, got, want)
		}
	}
}

func TestParseDockerInspectOutput(t *testing.T) {
	remoteTime := int64(1768977600) // 2026-01-21 附近
	raw := `[
  {
    "Id": "3e6ef24e3a12abcd0000000000000000000000000000000000000000000000",
    "Name": "/n8n",
    "Config": {
      "Image": "n8n:2.30.6",
      "Labels": {
        "com.docker.compose.project": "docker",
        "com.docker.compose.project.working_dir": "/root/docker"
      }
    },
    "Image": "sha256:deadbeef00000000000000000000000000000000000000000000000000000000",
    "State": {
      "Status": "running",
      "StartedAt": "2026-01-21T00:00:00Z",
      "Health": { "Status": "healthy" }
    },
    "NetworkSettings": {
      "Ports": {
        "27017/tcp": [{ "HostIp": "0.0.0.0", "HostPort": "27017" }],
        "80/tcp": [{ "HostIp": "::", "HostPort": "80" }]
      }
    }
  }
]`

	out := parseDockerInspectOutput(raw, remoteTime)
	if len(out) != 1 {
		t.Fatalf("len=%d want 1", len(out))
	}
	c := out[0]
	if c.Name != "n8n" || c.Project != "docker" || c.WorkDir != "/root/docker" {
		t.Fatalf("unexpected fields: %+v", c)
	}
	if c.State != "running" || c.Health != "healthy" || c.UptimeSec <= 0 {
		t.Fatalf("state/health/uptime wrong: %+v", c)
	}
	if len(c.Ports) != 2 {
		t.Fatalf("ports len=%d want 2: %+v", len(c.Ports), c.Ports)
	}
	var has27017, hasIPv6 bool
	for _, p := range c.Ports {
		if p.ContainerPort == 27017 && p.HostPort == 27017 && p.Protocol == "tcp" {
			has27017 = true
		}
		if p.HostIP == "::" && p.HostPort == 80 {
			hasIPv6 = true
		}
	}
	if !has27017 || !hasIPv6 {
		t.Fatalf("ports parsed wrong: %+v", c.Ports)
	}
}

func TestParseDockerInspectOutputStopped(t *testing.T) {
	raw := `[
  {
    "Id": "3e6ef24e3a12abcd0000000000000000000000000000000000000000000000",
    "Name": "/stopped",
    "Config": { "Image": "redis:8" },
    "Image": "sha256:beef000000000000000000000000000000000000000000000000000000000000",
    "State": { "Status": "exited", "StartedAt": "0001-01-01T00:00:00Z" },
    "NetworkSettings": { "Ports": {} }
  }
]`
	out := parseDockerInspectOutput(raw, 1768977600)
	if len(out) != 1 {
		t.Fatalf("len=%d want 1", len(out))
	}
	if out[0].UptimeSec != 0 || out[0].State != "exited" || out[0].Health != "" {
		t.Fatalf("stopped container parsed wrong: %+v", out[0])
	}
	if len(out[0].Ports) != 0 {
		t.Fatalf("stopped container should have no ports: %+v", out[0].Ports)
	}
}

func TestParseDockerStatsOutput(t *testing.T) {
	raw := "3e6ef24e3a12abcd\t0.08%\t353.6MiB / 7.7GiB\t0.46%\nbeef0000abcd\t1.2%\t24.44MiB / 2GiB\t1.10%\n"
	stats := parseDockerStatsOutput(raw)
	if len(stats) != 2 {
		t.Fatalf("len=%d want 2", len(stats))
	}
	n8n := stats["3e6ef24e3a12abcd"]
	if n8n.cpu < 0.079 || n8n.cpu > 0.081 {
		t.Fatalf("cpu=%f", n8n.cpu)
	}
	if n8n.memUsage != "353.6MiB" {
		t.Fatalf("memUsage=%q", n8n.memUsage)
	}
	if n8n.memPercent < 0.45 || n8n.memPercent > 0.47 {
		t.Fatalf("memPercent=%f", n8n.memPercent)
	}
}

func TestParseDockerImagesOutput(t *testing.T) {
	raw := "sha256:aaaa11112222\tnginx-ui-fp\t1.31.1\t238.1MB\t2026-12-01 10:00:00 +0800 CST\nsha256:bbbb33334444\t<none>\t<none>\t1.2GB\t2026-11-01 10:00:00 +0800 CST\n"
	imgs := parseDockerImagesOutput(raw)
	if len(imgs) != 2 {
		t.Fatalf("len=%d want 2", len(imgs))
	}
	if imgs[0].Repository != "nginx-ui-fp" || imgs[0].Tag != "1.31.1" || imgs[0].Size != "238.1MB" {
		t.Fatalf("img[0]=%+v", imgs[0])
	}
	if imgs[1].Repository != "<none>" || imgs[1].Tag != "<none>" {
		t.Fatalf("img[1]=%+v", imgs[1])
	}
	if imgs[1].SizeBytes <= imgs[0].SizeBytes {
		t.Fatalf("size order wrong: %d vs %d", imgs[1].SizeBytes, imgs[0].SizeBytes)
	}
}

func TestParseDockerSystemDFOutput(t *testing.T) {
	raw := "Images\t11\t8\t1.2GB\t300MB\nContainers\t8\t8\t2.4GB\t0B\nLocal Volumes\t3\t2\t500MB\t100MB\nBuild Cache\t5\t0\t800MB\t800MB\n"
	rows := parseDockerSystemDFOutput(raw)
	if len(rows) != 4 {
		t.Fatalf("len=%d want 4", len(rows))
	}
	if rows[0].TypeLabel != "镜像" || rows[0].TotalCount != 11 || rows[0].ActiveCount != 8 {
		t.Fatalf("rows[0]=%+v", rows[0])
	}
	if rows[1].TypeLabel != "容器" || rows[2].TypeLabel != "卷" || rows[3].TypeLabel != "构建缓存" {
		t.Fatalf("labels wrong: %+v", rows)
	}
}
