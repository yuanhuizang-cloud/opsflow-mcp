package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/bridge"
	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/opsflow"
	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/setup"
)

var draftTarget = regexp.MustCompile(`^ready ([1-9][0-9]{0,17}) (0|[1-9][0-9]{0,8})$`)

type draftInput struct {
	Name            string `json:"name,omitempty" jsonschema:"目标服务的精确名称。已有单服务绑定时可以省略"`
	Operation       string `json:"operation" jsonschema:"create 建草稿，status 按操作编号查找草稿，check_conflicts 检查该草稿与平台最新配置的冲突"`
	OperationID     string `json:"operation_id" jsonschema:"由客户端为每次新的变更生成唯一操作编号，重试及后续查询必须沿用原编号，8 至 48 个小写字母、数字或连字符；结果未知时沿用原编号查询"`
	ExpectedVersion *int   `json:"expected_version,omitempty" jsonschema:"可选，创建时预期的配置版本，省略时核对页面当前版本"`
}

type browserCaller interface {
	Call(context.Context, bridge.Command) (bridge.Result, error)
}

func addDraftTool(server *mcp.Server, browser browserCaller, grant setup.DraftGrant) {
	description := "按服务名称创建、查询服务配置草稿或检测冲突。由客户端生成并复用操作编号。"
	if grant.Name != "" {
		description += fmt.Sprintf(" 当前绑定 %s (ID %s)。", grant.Name, grant.ServiceID)
	}
	mcp.AddTool(server, &mcp.Tool{Name: "opsflow_service_draft", Description: description}, func(ctx context.Context, _ *mcp.CallToolRequest, input draftInput) (*mcp.CallToolResult, any, error) {
		message, err := serviceDraft(ctx, browser, grant, input)
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: message}}}, nil, nil
	})
}

func serviceDraft(ctx context.Context, browser browserCaller, grant setup.DraftGrant, input draftInput) (string, error) {
	if !setup.ValidOperationID(input.OperationID) {
		return "", errors.New("操作编号需以字母或数字开头，并且由 8 至 48 个小写字母、数字或连字符组成")
	}
	action := ""
	switch input.Operation {
	case "create":
		action = "create_draft"
	case "status":
		action = "draft_status"
	case "check_conflicts":
		action = "draft_conflicts"
	default:
		return "", errors.New("operation 仅接受 create、status 或 check_conflicts")
	}
	name, err := opsflow.ValidateName(defaultValue(input.Name, grant.Name))
	if err != nil {
		return "", errors.New("请提供目标服务的精确名称")
	}
	if grant.Name != "" && name != grant.Name {
		return "", errors.New("目标服务与本机已有绑定不符")
	}
	c := bridge.Command{MatchName: grant.Name == "", Action: action, Origin: grant.Origin, Resource: "service_config", Name: name, ServiceID: grant.ServiceID, AppID: grant.AppID, Environment: grant.Environment, Namespace: grant.Namespace, OperationID: input.OperationID}
	if input.ExpectedVersion != nil && *input.ExpectedVersion < 0 {
		return "", errors.New("expected_version 需要是非负整数")
	}
	authorize := func() error {
		current, err := setup.LoadDraftGrant(grant.Settings)
		if err != nil {
			return err
		}
		if current == nil || *current != grant {
			return errors.New("草稿授权已撤销或服务范围已变更")
		}
		return nil
	}
	if err := authorize(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 42*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	c.Deadline = deadline.UnixMilli()
	prepare := c
	prepare.Action = "prepare_draft"
	reply, err := draftReply(ctx, browser, prepare)
	if err != nil {
		return "", err
	}
	target := draftTarget.FindStringSubmatch(reply)
	if target == nil || (grant.ServiceID != "" && grant.ServiceID != target[1]) {
		return "", errors.New("无法核对页面服务 ID 或配置版本，请确认已重新加载新版扩展")
	}
	if err := authorize(); err != nil {
		return "", err
	}
	c.ServiceID = target[1]
	if c.Action == "create_draft" {
		service := setup.DraftGrant{Settings: grant.Settings, Name: name, ServiceID: c.ServiceID}
		claimed, err := service.DraftClaimed(c.OperationID)
		if err != nil {
			return "", err
		}
		if !claimed {
			if input.ExpectedVersion != nil && strconv.Itoa(*input.ExpectedVersion) != target[2] {
				return "", errors.New("服务配置版本与预期基线不一致")
			}
			if err := service.BindDraftTarget(c.OperationID); err != nil {
				return "", err
			}
			first, err := service.ClaimDraft(c.OperationID)
			if err != nil {
				return "", err
			}
			claimed = !first
		}
		if claimed {
			c.Action = "draft_status"
		} else {
			c.Baseline = target[2]
		}
	}
	result, err := draftReply(ctx, browser, c)
	if err != nil {
		if c.Action == "create_draft" {
			return "", fmt.Errorf("草稿创建结果待核对。请以同一操作编号查询 status。%w", err)
		}
		return "", err
	}
	state, version, ok := strings.Cut(result, " ")
	n, parseErr := strconv.ParseUint(version, 10, 32)
	if !ok || parseErr != nil || strconv.FormatUint(n, 10) != version {
		return "", errors.New("页面没有返回可核对的草稿版本")
	}
	allowed := state == "found" && (c.Action == "create_draft" || c.Action == "draft_status") || (state == "clear" || state == "conflict") && c.Action == "draft_conflicts"
	if !allowed {
		return "", errors.New("草稿状态与请求不一致")
	}
	label := map[string]string{"found": "已找到草稿", "clear": "平台检测无冲突", "conflict": "平台检测到冲突"}[state]
	return fmt.Sprintf("%s / %s / %s，服务 %s (ID %s)，操作 %s，%s v%d。", grant.AppID, grant.Environment, grant.Namespace, c.Name, c.ServiceID, c.OperationID, label, n), nil
}

func draftReply(ctx context.Context, browser browserCaller, c bridge.Command) (string, error) {
	r, err := browser.Call(ctx, c)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(r.URL)
	if err != nil || u.User != nil || u.Scheme+"://"+u.Host != c.Origin || u.EscapedPath() != "/service/config" {
		return "", errors.New("草稿操作返回页面与授权站点不一致")
	}
	q := u.Query()
	for k, v := range map[string]string{"appId": c.AppID, "env": c.Environment, "namespace": c.Namespace} {
		if len(q[k]) != 1 || q.Get(k) != v {
			return "", errors.New("草稿操作返回页面与授权范围不一致")
		}
	}
	return r.Text, nil
}
