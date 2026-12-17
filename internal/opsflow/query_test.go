package opsflow

import "testing"

func TestValidateResource(t *testing.T) {
	for _, resource := range []string{"pods", "workloads", "services", "configmaps", "service_config"} {
		if _, err := ValidateResource(resource); err != nil {
			t.Errorf("ValidateResource(%q): %v", resource, err)
		}
	}
	for _, resource := range []string{"secrets", "../../pods", ""} {
		if _, err := ValidateResource(resource); err == nil {
			t.Errorf("ValidateResource(%q) expected an error", resource)
		}
	}
}

func TestValidateName(t *testing.T) {
	if got, err := ValidateName("example-service-conf"); err != nil || got != "example-service-conf" {
		t.Fatalf("ValidateName returned %q, %v", got, err)
	}
	for _, name := range []string{"", "../config", "name?query=1", "UPPER"} {
		if _, err := ValidateName(name); err == nil {
			t.Errorf("ValidateName(%q) expected an error", name)
		}
	}
}

func TestValidateTimeRange(t *testing.T) {
	if got, err := ValidateTimeRange(""); err != nil || got != "15m" {
		t.Fatalf("empty range = %q, %v; want 15m", got, err)
	}
	for _, value := range []string{"15m", "1h", "today"} {
		if _, err := ValidateTimeRange(value); err != nil {
			t.Errorf("ValidateTimeRange(%q): %v", value, err)
		}
	}
	if _, err := ValidateTimeRange("all"); err == nil {
		t.Fatal("unbounded time range should be rejected")
	}
}

func TestClampRows(t *testing.T) {
	for _, test := range []struct{ input, fallback, want int }{{0, 30, 30}, {-1, 50, 50}, {10, 30, 10}, {1000, 30, 100}} {
		if got := ClampRows(test.input, test.fallback); got != test.want {
			t.Errorf("ClampRows(%d, %d) = %d, want %d", test.input, test.fallback, got, test.want)
		}
	}
}

func TestRedactSensitive(t *testing.T) {
	input := "password: 123456\napiKey: abc123\ndbPassWord: topsecret\nissuer: example-service"
	got := RedactSensitive(input)
	for _, secret := range []string{"123456", "abc123", "topsecret"} {
		if contains(got, secret) {
			t.Errorf("sensitive value %q was not redacted in %q", secret, got)
		}
	}
	if !contains(got, "issuer: example-service") {
		t.Errorf("non-sensitive setting was changed: %q", got)
	}
}

func contains(text, part string) bool {
	for i := 0; i+len(part) <= len(text); i++ {
		if text[i:i+len(part)] == part {
			return true
		}
	}
	return false
}
