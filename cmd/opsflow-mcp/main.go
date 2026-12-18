package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/bridge"
	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/opsflow"
	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/setup"
)

type listInput struct {
	Resource    string `json:"resource" jsonschema:"pods, workloads, services, configmaps, or service_config"`
	Namespace   string `json:"namespace,omitempty" jsonschema:"Kubernetes namespace; defaults to personal settings"`
	Name        string `json:"name,omitempty" jsonschema:"Optional exact resource name filter"`
	AppID       string `json:"app_id,omitempty" jsonschema:"Opsflow app ID; defaults to personal settings"`
	Environment string `json:"environment,omitempty" jsonschema:"Opsflow environment; defaults to personal settings"`
	MaxRows     int    `json:"max_rows,omitempty" jsonschema:"Maximum visible rows to return, from 1 to 100; defaults to 30"`
}

type logsInput struct {
	Namespace   string `json:"namespace,omitempty" jsonschema:"Kubernetes namespace; defaults to personal settings"`
	Query       string `json:"query,omitempty" jsonschema:"Opsflow historical log query, such as timeout AND refused"`
	TimeRange   string `json:"time_range,omitempty" jsonschema:"15m, 1h, or today; defaults to 15m"`
	AppID       string `json:"app_id,omitempty" jsonschema:"Opsflow app ID; defaults to personal settings"`
	Environment string `json:"environment,omitempty" jsonschema:"Opsflow environment; defaults to personal settings"`
	MaxRows     int    `json:"max_rows,omitempty" jsonschema:"Maximum log rows to return, from 1 to 100; defaults to 50"`
}

type configMapInput struct {
	Name        string `json:"name" jsonschema:"Exact ConfigMap name"`
	Namespace   string `json:"namespace,omitempty" jsonschema:"Kubernetes namespace; defaults to personal settings"`
	AppID       string `json:"app_id,omitempty" jsonschema:"Opsflow app ID; defaults to personal settings"`
	Environment string `json:"environment,omitempty" jsonschema:"Opsflow environment; defaults to personal settings"`
}

func main() {
	if len(os.Args) > 1 {
		if err := setup.Run(os.Args[1:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	defaults, err := setup.LoadScope()
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	bridgeServer := bridge.New()
	owner, err := bridgeServer.Start(ctx)
	if err != nil {
		log.Fatal(err)
	}
	if !owner {
		log.Printf("已有 Opsflow 桥接实例在运行，本实例以复用模式接入")
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "opsflow-mcp", Version: setup.Version}, nil)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "opsflow_list_resources",
		Description: "只读查询 Opsflow 当前账号可见的 Pod、工作负载、Service、ConfigMap 列表或服务配置；service_config 可传 name 打开对应服务配置详情。",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input listInput) (*mcp.CallToolResult, any, error) {
		resource, err := opsflow.ValidateResource(input.Resource)
		if err != nil {
			return nil, nil, err
		}
		namespace, err := opsflow.ValidateNamespace(defaultValue(input.Namespace, defaults.Namespace))
		if err != nil {
			return nil, nil, err
		}
		command := bridge.Command{
			Action:      "query",
			Resource:    resource,
			Namespace:   namespace,
			Name:        strings.TrimSpace(input.Name),
			AppID:       defaultValue(input.AppID, defaults.AppID),
			Environment: defaultValue(input.Environment, defaults.Environment),
			MaxRows:     opsflow.ClampRows(input.MaxRows, 30),
		}
		if resource == "service_config" && command.Name != "" {
			return serviceDetail(ctx, bridgeServer, command, defaults.Origin)
		}
		return callTool(ctx, bridgeServer, command, defaults.Origin)
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "opsflow_search_logs",
		Description: "在 Opsflow 历史日志页面按查询语句和时间范围检索当前账号可见的日志；结果默认脱敏并限制条数。",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input logsInput) (*mcp.CallToolResult, any, error) {
		timeRange, err := opsflow.ValidateTimeRange(input.TimeRange)
		if err != nil {
			return nil, nil, err
		}
		namespace, err := opsflow.ValidateNamespace(defaultValue(input.Namespace, defaults.Namespace))
		if err != nil {
			return nil, nil, err
		}
		if len(input.Query) > 500 {
			return nil, nil, errors.New("日志查询语句最多 500 个字符")
		}
		command := bridge.Command{
			Action:      "search_logs",
			Resource:    "logs",
			Namespace:   namespace,
			Query:       strings.TrimSpace(input.Query),
			TimeRange:   timeRange,
			AppID:       defaultValue(input.AppID, defaults.AppID),
			Environment: defaultValue(input.Environment, defaults.Environment),
			MaxRows:     opsflow.ClampRows(input.MaxRows, 50),
		}
		return callTool(ctx, bridgeServer, command, defaults.Origin)
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "opsflow_read_configmap",
		Description: "只读打开指定 ConfigMap 详情。配置详情仅展示可识别的低敏参数，其他值隐藏。",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input configMapInput) (*mcp.CallToolResult, any, error) {
		name, err := opsflow.ValidateName(input.Name)
		if err != nil {
			return nil, nil, err
		}
		namespace, err := opsflow.ValidateNamespace(defaultValue(input.Namespace, defaults.Namespace))
		if err != nil {
			return nil, nil, err
		}
		command := bridge.Command{
			Action:      "read_configmap",
			Resource:    "configmaps",
			Namespace:   namespace,
			Name:        name,
			AppID:       defaultValue(input.AppID, defaults.AppID),
			Environment: defaultValue(input.Environment, defaults.Environment),
			MaxRows:     30,
		}
		return callTool(ctx, bridgeServer, command, defaults.Origin)
	})

	addInspectTool(server, bridgeServer, defaults)
	addRolloutTools(server, bridgeServer, defaults)
	grant, err := setup.LoadDraftGrant(defaults)
	if err != nil {
		log.Print("草稿授权不可用，保留只读查询")
	}
	if grant != nil {
		addDraftTool(server, bridgeServer, *grant)
	}
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}

func callTool(parent context.Context, bridgeServer *bridge.Server, command bridge.Command, origin string) (*mcp.CallToolResult, any, error) {
	if err := (setup.Scope{AppID: command.AppID, Environment: command.Environment, Namespace: command.Namespace}).Validate(); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()
	result, err := bridgeServer.Call(ctx, command)
	if err != nil {
		return nil, nil, fmt.Errorf("Opsflow 查询失败: %w", err)
	}
	page, err := url.Parse(result.URL)
	if err != nil || page.Scheme+"://"+page.Host != origin || page.User != nil {
		return nil, nil, errors.New("无法核对返回页面，请刷新 OpsFlow 页面后重试")
	}
	params := page.Query()
	if command.Action == "observe_rollout" {
		if page.EscapedPath() != observationRoutes[command.Resource] || len(params["appId"]) != 1 || len(params["env"]) != 1 || len(params["namespace"]) != 1 {
			return nil, nil, errors.New("返回的上线核验页面或范围不匹配")
		}
	}
	if params.Get("appId") != command.AppID || params.Get("env") != command.Environment || params.Get("namespace") != command.Namespace {
		return nil, nil, errors.New("返回页面的查询范围与请求不一致，请重试")
	}
	if command.Action == "read_configmap" && (page.EscapedPath() != "/k8s/configmaps/"+command.Name ||
		result.VerifiedConfigMap != command.Name || len(params["appId"]) != 1 || len(params["env"]) != 1 || len(params["namespace"]) != 1) {
		return nil, nil, errors.New("未收到目标 ConfigMap 的读取凭据，请重新加载新版扩展并刷新 OpsFlow 页面")
	}
	page.RawQuery = url.Values{"appId": {command.AppID}, "env": {command.Environment}, "namespace": {command.Namespace}}.Encode()
	page.Fragment = ""
	text := opsflow.RedactSensitive(result.Text)
	if command.Action == "read_configmap" {
		text = opsflow.ConfigSummary(result.Text)
		if strings.TrimSpace(result.Text) == "" {
			text += "\n已核对 ConfigMap 身份，未找到可展示的简单参数"
		}
	}
	scope := fmt.Sprintf("App=%s  env=%s  namespace=%s", command.AppID, command.Environment, command.Namespace)
	if command.TimeRange != "" {
		scope += "  time_range=" + command.TimeRange
	}
	text = scope + "\n页面: " + page.String() + "\n\n" + text
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
}

func defaultValue(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}
