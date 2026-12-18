package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"

	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/opsflow"
)

const Version = "0.4.1"
const HostName = "io.github.yuanhuizang_cloud.opsflow_mcp"
const ExtensionID = "jbahjlajjhjkoahafjbkhmabmaaghckh"

type Scope struct {
	AppID       string
	Environment string
	Namespace   string
}

var appID = regexp.MustCompile("^[0-9]{1,12}$")
var environment = regexp.MustCompile("^[A-Za-z0-9_-]{1,40}$")

func (s Scope) Validate() error {
	if !appID.MatchString(s.AppID) || !environment.MatchString(s.Environment) {
		return errors.New("请从本人 OpsFlow 页面确认 appId、env 和 namespace，首次安装需要三个值")
	}
	ns, err := opsflow.ValidateNamespace(s.Namespace)
	if err == nil && ns != s.Namespace {
		return errors.New("namespace 不能包含前后空格")
	}
	return err
}

func configDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "OpsFlowMCP-Desktop"), nil
}

type Settings struct {
	Scope
	Origin string
}

func LoadScope() (Settings, error) {
	var s Settings
	dir, err := configDir()
	if err != nil {
		return s, err
	}
	b, err := os.ReadFile(filepath.Join(dir, "scope.json"))
	if os.IsNotExist(err) {
		return s, errors.New("尚未配置站点，请先运行 --install")
	}
	if err != nil {
		return s, err
	}
	if err = json.Unmarshal(b, &s); err != nil {
		return s, err
	}
	s.Origin, err = normalizeOrigin(s.Origin)
	if err != nil {
		return s, err
	}
	return s, s.Validate()
}

// 用同目录临时文件替换；相同内容可直接复用，包括正在运行的程序。
func writeFile(path string, data []byte, mode os.FileMode) error {
	if current, err := os.ReadFile(path); err == nil && bytes.Equal(current, data) {
		return os.Chmod(path, mode)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".opsflow-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(mode)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(path, b, 0600)
}

type installation struct {
	Command   string
	Extension string
	Manifest  string
}

func prepare(root string, args []string) (installation, error) {
	var info installation
	dir, err := configDir()
	if err != nil {
		return info, err
	}
	var scope Settings
	if len(args) == 4 {
		origin, err := normalizeOrigin(args[0])
		if err != nil {
			return info, err
		}
		scope = Settings{Scope: Scope{args[1], args[2], args[3]}, Origin: origin}
	} else if len(args) == 0 {
		scope, err = LoadScope()
		if err != nil {
			return info, err
		}
	} else {
		return info, errors.New("需要同时提供站点地址、appId、env、namespace")
	}
	if err = scope.Validate(); err != nil {
		return info, err
	}
	installDir := dir
	suffix := ""
	if runtime.GOOS == "windows" {
		local, err := os.UserCacheDir()
		if err != nil {
			return info, err
		}
		installDir = filepath.Join(local, "OpsFlowMCP-Desktop")
		suffix = ".exe"
	}
	release := filepath.Join(installDir, "versions", Version)
	info.Command = filepath.Join(release, "opsflow-mcp"+suffix)
	info.Extension = filepath.Join(installDir, "extension")
	install := func(src, dst string, mode os.FileMode) error {
		b, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		return writeFile(dst, b, mode)
	}
	for _, name := range []string{"opsflow-mcp", "opsflow-native-host"} {
		file := name + suffix
		if err = install(filepath.Join(root, "bin", runtime.GOOS+"-"+runtime.GOARCH, file), filepath.Join(release, file), 0700); err != nil {
			return info, err
		}
	}
	for _, file := range []string{"js-yaml.min.js", "js-yaml.LICENSE", "inspect.js", "content.js", "draft.js", "rollout.js", "service_worker.js"} {
		if err = install(filepath.Join(root, "extension", file), filepath.Join(info.Extension, file), 0600); err != nil {
			return info, err
		}
	}
	if err = installSite(root, info.Extension, scope.Origin); err != nil {
		return info, err
	}
	info.Manifest = filepath.Join(installDir, HostName+".json")
	if runtime.GOOS == "darwin" {
		base, err := os.UserConfigDir()
		if err != nil {
			return info, err
		}
		info.Manifest = filepath.Join(base, "Google", "Chrome", "NativeMessagingHosts", HostName+".json")
	}
	manifest := map[string]any{"name": HostName, "type": "stdio", "description": "OpsFlow MCP", "path": filepath.Join(release, "opsflow-native-host"+suffix), "allowed_origins": []string{"chrome-extension://" + ExtensionID + "/"}}
	if err = writeJSON(info.Manifest, manifest); err != nil {
		return info, err
	}
	return info, writeJSON(filepath.Join(dir, "scope.json"), scope)
}

func Run(args []string) error {
	if len(args) > 0 && (args[0] == "--enable-drafts" || args[0] == "--disable-drafts") {
		return configureDrafts(args)
	}
	if len(args) == 1 && args[0] == "--doctor" {
		return health()
	}
	if len(args) < 2 || (args[0] != "--prepare" && args[0] != "--install") {
		return fmt.Errorf("用法: --install 解压目录 [origin appId env namespace]")
	}
	root, err := filepath.Abs(args[1])
	if err != nil {
		return err
	}
	info, err := prepare(root, args[2:])
	if err != nil {
		return err
	}
	if runtime.GOOS == "windows" && args[0] == "--install" {
		reg := filepath.Join(os.Getenv("SystemRoot"), "System32", "reg.exe")
		key := `HKCU\Software\Google\Chrome\NativeMessagingHosts\` + HostName
		if out, err := exec.Command(reg, "add", key, "/ve", "/t", "REG_SZ", "/d", info.Manifest, "/f").CombinedOutput(); err != nil {
			return fmt.Errorf("Chrome 宿主注册失败: %w (%s)", err, out)
		}
	}
	return json.NewEncoder(os.Stdout).Encode(info)
}
