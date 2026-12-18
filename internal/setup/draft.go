package setup

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/opsflow"
)

type DraftGrant struct {
	Settings
	Name      string
	ServiceID string
	Disabled  bool `json:"disabled,omitempty"`
}

var serviceIDPattern = regexp.MustCompile("^[1-9][0-9]{0,17}$")
var operationIDPattern = regexp.MustCompile("^[a-z0-9][a-z0-9-]{7,47}$")

func (g DraftGrant) valid() bool {
	name, err := opsflow.ValidateName(g.Name)
	return err == nil && name == g.Name && serviceIDPattern.MatchString(g.ServiceID)
}

func configureDrafts(args []string) error {
	dir, err := configDir()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "draft-grant.json")
	if len(args) == 1 && args[0] == "--disable-drafts" {
		return writeJSON(path, DraftGrant{Disabled: true})
	}
	if len(args) == 1 && args[0] == "--enable-drafts" {
		err := os.Remove(path)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if len(args) != 3 || args[0] != "--enable-drafts" {
		return errors.New("用法: --enable-drafts [服务名 服务ID] 或 --disable-drafts")
	}
	scope, err := LoadScope()
	if err != nil {
		return err
	}
	grant := DraftGrant{Settings: scope, Name: args[1], ServiceID: args[2]}
	if !grant.valid() {
		return errors.New("服务名称或服务 ID 无效")
	}
	return writeJSON(path, grant)
}

// 安装范围变化或用户撤销授权后，正在运行的 MCP 实例也会停止接受新请求。
func LoadDraftGrant(scope Settings) (*DraftGrant, error) {
	dir, err := configDir()
	if err != nil {
		return nil, err
	}
	current, err := LoadScope()
	if err != nil {
		return nil, err
	}
	if current != scope {
		return nil, nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "draft-grant.json"))
	if os.IsNotExist(err) {
		return &DraftGrant{Settings: scope}, nil
	}
	if err != nil {
		return nil, err
	}
	var grant DraftGrant
	if json.Unmarshal(raw, &grant) != nil {
		return nil, errors.New("草稿设置文件损坏")
	}
	if grant.Disabled {
		return nil, nil
	}
	if !grant.valid() {
		return nil, errors.New("草稿服务绑定无效")
	}
	if grant.Settings != scope {
		return nil, nil
	}
	return &grant, nil
}

func ValidOperationID(id string) bool { return operationIDPattern.MatchString(id) }

func (g DraftGrant) requestPath(id string) (string, error) {
	if !ValidOperationID(id) {
		return "", errors.New("操作编号格式无效")
	}
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	key, err := json.Marshal([]string{g.Origin, g.AppID, g.Environment, g.Namespace, g.ServiceID, g.Name, id})
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "draft-requests", fmt.Sprintf("%x", sha256.Sum256(key))), nil
}

// 将同一范围、服务名和操作编号固定到首次解析的 ID，防止同名服务重建后重复创建。
func (g DraftGrant) BindDraftTarget(id string) error {
	key := g
	key.ServiceID = ""
	path, err := key.requestPath(id)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if string(b) != g.ServiceID {
			return errors.New("无法核对原操作编号绑定的服务 ID，请先核对原草稿")
		}
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString(g.ServiceID)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func (g DraftGrant) DraftClaimed(id string) (bool, error) {
	path, err := g.requestPath(id)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

// 在发送写请求之前持久占位，进程退出或响应丢失时也不会自动再次创建。
func (g DraftGrant) ClaimDraft(id string) (bool, error) {
	path, err := g.requestPath(id)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return false, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, f.Close()
}
