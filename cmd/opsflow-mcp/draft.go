package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/bridge"
	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/setup"
)

type draftInput struct {
	Operation       string `json:"operation" jsonschema:"create 建草稿，status 按操作编号查找草稿，check_conflicts 检查该草稿与平台最新配置的冲突"`
	OperationID     string `json:"operation_id" jsonschema:"一次变更使用同一操作编号，8 至 48 个小写字母、数字或连字符；结果未知时沿用原编号查询"`
	ExpectedVersion *int   `json:"expected_version,omitempty" jsonschema:"create 必填，服务配置列表中预期的已发布版本号"`
}

type browserCaller interface {
	Call(context.Context, bridge.Command) (bridge.Result, error)
}

func addDraftTool(server *mcp.Server, browser browserCaller, grant setup.DraftGrant) {
	mcp.AddTool(server, &mcp.Tool{Name: "opsflow_service_draft", Description: fmt.Sprintf("在已启用的 %s/%s/%s 服务 %s (ID %s) 创建草稿、查询草稿或检测冲突。", grant.AppID, grant.Environment, grant.Namespace, grant.Name, grant.ServiceID)}, func(ctx context.Context, _ *mcp.CallToolRequest, input draftInput) (*mcp.CallToolResult, any, error) {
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
	c := bridge.Command{Action: action, Origin: grant.Origin, Resource: "service_config", Name: grant.Name, ServiceID: grant.ServiceID, AppID: grant.AppID, Environment: grant.Environment, Namespace: grant.Namespace, OperationID: input.OperationID}
	if input.Operation == "create" {
		if input.ExpectedVersion == nil || *input.ExpectedVersion < 0 {
			return "", errors.New("创建草稿需要非负的 expected_version")
		}
		c.Baseline = strconv.Itoa(*input.ExpectedVersion)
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
	if c.Action == "create_draft" {
		claimed, err := grant.DraftClaimed(c.OperationID)
		if err != nil {
			return "", err
		}
		if claimed {
			c.Action = "draft_status"
			c.Baseline = ""
		}
	}
	prepare := c
	prepare.Action = "prepare_draft"
	if _, err := draftReply(ctx, browser, prepare, "ready"); err != nil {
		return "", err
	}
	if err := authorize(); err != nil {
		return "", err
	}
	if c.Action == "create_draft" {
		first, err := grant.ClaimDraft(c.OperationID)
		if err != nil {
			return "", err
		}
		if !first {
			c.Action = "draft_status"
			c.Baseline = ""
		}
	}
	result, err := draftReply(ctx, browser, c, "")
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
	return fmt.Sprintf("%s / %s / %s，服务 %s (ID %s)，操作 %s，%s v%d。", grant.AppID, grant.Environment, grant.Namespace, grant.Name, grant.ServiceID, c.OperationID, label, n), nil
}

func draftReply(ctx context.Context, browser browserCaller, c bridge.Command, expected string) (string, error) {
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
	if expected != "" && r.Text != expected {
		return "", errors.New("草稿页面准备失败")
	}
	return r.Text, nil
}
