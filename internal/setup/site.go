package setup

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var dnsLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var numericEnd = regexp.MustCompile(`^(?:[0-9]+|0x[0-9a-f]*)$`)

func normalizeOrigin(value string) (string, error) {
	invalid := errors.New("站点地址应为 http(s)://主机[:端口]，可使用 DNS 名或 IPv4 地址")
	raw := strings.TrimSpace(value)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || (u.EscapedPath() != "" && u.EscapedPath() != "/") || strings.ContainsAny(raw, "?#") || strings.HasSuffix(u.Host, ":") {
		return "", invalid
	}
	host := strings.ToLower(u.Hostname())
	if len(host) > 253 {
		return "", invalid
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if !dnsLabel.MatchString(label) {
			return "", invalid
		}
	}
	// 浏览器会把部分数字形式的域名规范化为另一种 IPv4 表示。
	if numericEnd.MatchString(labels[len(labels)-1]) && net.ParseIP(host) == nil {
		return "", invalid
	}
	port := u.Port()
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", invalid
		}
		if !(u.Scheme == "https" && n == 443 || u.Scheme == "http" && n == 80) {
			host = net.JoinHostPort(host, strconv.Itoa(n))
		}
	}
	return u.Scheme + "://" + host, nil
}

// Chrome 按协议和主机匹配，内容脚本在连接宿主前另行核对完整 origin（含端口）。
func installSite(root, dir, origin string) error {
	site, err := url.Parse(origin)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(root, "extension", "manifest.json"))
	if err != nil {
		return err
	}
	var manifest map[string]json.RawMessage
	if err = json.Unmarshal(raw, &manifest); err != nil {
		return err
	}
	var scripts []map[string]json.RawMessage
	if err = json.Unmarshal(manifest["content_scripts"], &scripts); err != nil {
		return err
	}
	if len(scripts) != 1 {
		return errors.New("扩展模板应包含一个页面脚本配置")
	}
	pattern, err := json.Marshal([]string{site.Scheme + "://" + site.Hostname() + "/*"})
	if err != nil {
		return err
	}
	manifest["host_permissions"] = pattern
	scripts[0]["matches"] = pattern
	manifest["content_scripts"], err = json.Marshal(scripts)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(origin)
	if err != nil {
		return err
	}
	if err = writeFile(filepath.Join(dir, "site.js"), []byte("globalThis.opsflowOrigin = "+string(encoded)+";\n"), 0600); err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, "manifest.json"), manifest)
}
