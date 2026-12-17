package opsflow

import (
	"regexp"
	"strings"
)

// 浏览器页面是展示文本，未知结构和多行值不能可靠地按字段名扫描脱敏。
// 仅输出可独立识别的简单参数，所有未识别的自由文本都留在页面里。
var fieldLine = regexp.MustCompile(`^\s*["']?([a-zA-Z][a-zA-Z0-9_.-]{0,79})["']?\s*(?:[:=]|\t)\s*(.*?)\s*$`)
var safeScalar = regexp.MustCompile(`(?i)^(?:true|false|[0-9]{1,9}(?:ms|s|m|h|Ki|Mi|Gi|%)?)$`)
var safeField = regexp.MustCompile(`(?i)(?:^|[_.-])(?:timeout|timeout_ms|timeout_seconds|retries|max_retries|replicas|port|enabled|interval|interval_ms|ttl)$`)

func ConfigSummary(raw string) string {
	lines := []string{"配置摘要（未识别的字段值及多行内容已隐藏）"}
	for _, line := range strings.Split(raw, "\n") {
		part := fieldLine.FindStringSubmatch(line)
		if part == nil {
			continue
		}
		key := part[1]
		value := strings.Trim(strings.TrimSpace(strings.TrimSuffix(part[2], ",")), "\"'")
		if !safeField.MatchString(key) || sensitivePattern.MatchString(key+"=x") || !safeScalar.MatchString(value) {
			value = "<已脱敏>"
		}
		lines = append(lines, key+"="+value)
	}
	return strings.Join(lines, "\n")
}
