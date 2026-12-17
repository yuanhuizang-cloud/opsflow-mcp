package setup

import "testing"

func TestOrigin(t *testing.T) {
	for input, want := range map[string]string{"https://DEMO.example.invalid:443/": "https://demo.example.invalid", "http://localhost:8080": "http://localhost:8080", "http://127.0.0.1:80": "http://127.0.0.1"} {
		got, err := normalizeOrigin(input)
		if err != nil || got != want {
			t.Errorf("normalizeOrigin(%q) = %q, %v", input, got, err)
		}
	}
	for _, input := range []string{"", "*", "file://localhost/", "https://*.example.invalid", "https://user@demo.invalid", "https://demo.invalid/path", "https://demo.invalid:0", "https://demo.invalid:65536", "https://demo.invalid?x=1", "https://demo.invalid/#", "http://127.1", "http://0x7f000001", "https://demo.invalid:"} {
		if _, err := normalizeOrigin(input); err == nil {
			t.Errorf("应拒绝 %q", input)
		}
	}
}
