package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/bridge"
	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/opsflow"
	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/setup"
)

type inspectInput struct {
	Pods      []string `json:"pods" jsonschema:"同一安装范围内的一至两个完整 Pod 名"`
	Container string   `json:"container,omitempty" jsonschema:"两个 Pod 中的目标容器名；单容器 Pod 可省略"`
}
type objectReader interface {
	Call(context.Context, bridge.Command) (bridge.Result, error)
}

func inspectObject(ctx context.Context, b objectReader, c bridge.Command, origin string, out any) error {
	if _, err := opsflow.ValidateName(c.Name); err != nil {
		return err
	}
	if err := (setup.Scope{AppID: c.AppID, Environment: c.Environment, Namespace: c.Namespace}).Validate(); err != nil {
		return err
	}
	c.Action = "inspect_object"
	expected := url.Values{"appId": {c.AppID}, "env": {c.Environment}, "namespace": {c.Namespace}}
	var path string
	switch c.Resource {
	case "pods":
		path = "/deploy/pod-detail"
		expected.Set("pod_name", c.Name)
		expected.Set("from", "pod-management")
	case "configmaps":
		path = "/k8s/configmaps/" + c.Name
	case "service_config":
		path = "/service/config"
	default:
		return errors.New("未知详情类型")
	}
	call, cancel := context.WithTimeout(ctx, 32*time.Second)
	defer cancel()
	reply, err := b.Call(call, c)
	if err != nil {
		return err
	}
	u, err := url.Parse(reply.URL)
	if err != nil || u.User != nil || u.Scheme+"://"+u.Host != origin || u.EscapedPath() != path || u.Query().Encode() != expected.Encode() {
		return errors.New("无法核对返回对象和范围，请检查扩展版本和页面")
	}
	if err := json.Unmarshal([]byte(reply.Text), out); err != nil {
		return errors.New("未收到结构化详情，请刷新新版扩展")
	}
	return nil
}

func textResult(s string) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}, nil, nil
}

func serviceDetail(ctx context.Context, b objectReader, c bridge.Command, origin string) (*mcp.CallToolResult, any, error) {
	var v struct {
		Service, ID, Version, Summary string
	}
	if err := inspectObject(ctx, b, c, origin, &v); err != nil {
		return nil, nil, err
	}
	if v.Service != c.Name || v.ID == "" || v.Version == "" {
		return nil, nil, errors.New("服务名称或配置版本未确认")
	}
	return textResult(fmt.Sprintf("应用 %s / %s / %s，服务 %s，服务 ID %s，列表配置版本 %s。已核对服务只读详情。\n%s", c.AppID, c.Environment, c.Namespace, v.Service, v.ID, v.Version, opsflow.ConfigSummary(v.Summary)))
}

type configRef struct {
	Name string
}
type podEvidence struct {
	Incomplete bool
	Container  string
	Image      string
	ImageID    string `json:"image_id"`
	Refs       []configRef
}

func addInspectTool(server *mcp.Server, b *bridge.Server, s setup.Settings) {
	mcp.AddTool(server, &mcp.Tool{Name: "opsflow_inspect_pods", Description: "核对安装范围内一至两个 Pod 的声明镜像、运行时 imageID 和 ConfigMap 卷引用。"}, func(ctx context.Context, _ *mcp.CallToolRequest, in inspectInput) (*mcp.CallToolResult, any, error) {
		text, err := inspectPods(ctx, b, s, in)
		if err != nil {
			return nil, nil, err
		}
		return textResult(text)
	})
}
func inspectPods(ctx context.Context, b objectReader, s setup.Settings, in inspectInput) (string, error) {
	if len(in.Pods) < 1 || len(in.Pods) > 2 || len(in.Pods) == 2 && in.Pods[0] == in.Pods[1] {
		return "", errors.New("需要一个或两个不同的完整 Pod 名")
	}
	for _, name := range in.Pods {
		if normalized, err := opsflow.ValidateName(name); err != nil || normalized != name {
			return "", errors.New("Pod 名称格式无效")
		}
	}
	if in.Container != "" {
		if _, err := opsflow.ValidateName(in.Container); err != nil {
			return "", err
		}
	}
	base := bridge.Command{AppID: s.AppID, Environment: s.Environment, Namespace: s.Namespace, Container: in.Container}
	lines := []string{fmt.Sprintf("应用 %s / %s / %s", s.AppID, s.Environment, s.Namespace)}
	for _, name := range in.Pods {
		cmd := base
		cmd.Resource = "pods"
		cmd.Name = name
		var pod podEvidence
		if err := inspectObject(ctx, b, cmd, s.Origin, &pod); err != nil {
			return "", fmt.Errorf("读取 Pod %s：%w", name, err)
		}
		if pod.Container == "" || in.Container != "" && pod.Container != in.Container {
			return "", errors.New("未确认目标容器")
		}
		image := pod.ImageID
		if image == "" {
			image = "未返回"
		}
		declared := pod.Image
		if declared == "" {
			declared = "未返回"
		}
		lines = append(lines, fmt.Sprintf("%s / %s：声明镜像=%s，imageID=%s", name, pod.Container, declared, image))
		if len(pod.Refs) == 0 && !pod.Incomplete {
			lines = append(lines, "目标容器的 YAML 中没有 ConfigMap 卷挂载")
		}
		if pod.Incomplete {
			lines = append(lines, "部分挂载路径未能解析")
		}
		for _, ref := range pod.Refs {
			if _, err := opsflow.ValidateName(ref.Name); err != nil {
				return "", errors.New("ConfigMap 引用名称无效")
			}
			lines = append(lines, "挂载 ConfigMap "+ref.Name)
		}
	}
	return strings.Join(lines, "\n"), nil
}
