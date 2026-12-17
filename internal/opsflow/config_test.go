package opsflow

import (
	"strings"
	"testing"
)

func TestConfigSummary(t *testing.T) {
	raw := "TIMEOUT=30s\nAPI_TOKEN=private-value\nDB_PASSWORD: |\n  secret continued\nSERVICE_PORT\t8080\naccess_key_timeout=123\nprivate-key: -----BEGIN PRIVATE KEY-----\nvector\nTIMEOUT: abc\nAPI_TOKEN: \"code 999\""
	got := ConfigSummary(raw)
	for _, bad := range []string{"private-value", "continued", "abc", "123", "vector", "999", "BEGIN"} {
		if strings.Contains(got, bad) {
			t.Fatalf("配置摘要包含不应展示的值 %q", bad)
		}
	}
	for _, want := range []string{"TIMEOUT=30s", "API_TOKEN=<已脱敏>", "SERVICE_PORT=8080"} {
		if !strings.Contains(got, want) {
			t.Fatalf("缺少 %q", want)
		}
	}
}
