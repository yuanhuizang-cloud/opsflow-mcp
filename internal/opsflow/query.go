package opsflow

import (
	"errors"
	"regexp"
	"strings"
)

var namePattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9.-]{0,251}[a-z0-9])?$`)
var namespacePattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var sensitivePattern = regexp.MustCompile(`(?im)(\b[^\s:=]*(?:password|passwd|secret|token|api.?key|access.?key|client.?secret|private.?key)[^\s:=]*\s*[:=]\s*)(?:"[^"]*"|'[^']*'|[^\s,;]+)`)

var allowedResources = map[string]struct{}{
	"pods":           {},
	"workloads":      {},
	"services":       {},
	"configmaps":     {},
	"service_config": {},
}

func ValidateResource(resource string) (string, error) {
	resource = strings.TrimSpace(strings.ToLower(resource))
	if _, ok := allowedResources[resource]; !ok {
		return "", errors.New("resource 必须是 pods、workloads、services、configmaps 或 service_config")
	}
	return resource, nil
}

func ValidateName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if !namePattern.MatchString(name) {
		return "", errors.New("资源名称格式无效")
	}
	return name, nil
}

func ValidateNamespace(namespace string) (string, error) {
	namespace = strings.TrimSpace(namespace)
	if !namespacePattern.MatchString(namespace) {
		return "", errors.New("namespace 格式无效")
	}
	return namespace, nil
}

func ValidateTimeRange(value string) (string, error) {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" {
		return "15m", nil
	}
	switch value {
	case "15m", "1h", "today":
		return value, nil
	default:
		return "", errors.New("time_range 必须是 15m、1h 或 today")
	}
}

func ClampRows(rows, fallback int) int {
	if fallback < 1 {
		fallback = 30
	}
	if rows <= 0 {
		return fallback
	}
	if rows > 100 {
		return 100
	}
	return rows
}

func RedactSensitive(text string) string {
	return sensitivePattern.ReplaceAllString(text, `${1}<已脱敏>`)
}
