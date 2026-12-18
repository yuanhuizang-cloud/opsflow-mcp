package main

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/bridge"
	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/opsflow"
	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/setup"
)

type podCheckInput struct {
	Name       string `json:"name" jsonschema:"工作负载名称，匹配 Deployment 或 StatefulSet 的标准 Pod 名称"`
	ReleasedAt string `json:"released_at" jsonschema:"上线历史中显示的站点本地时间，格式为 YYYY-MM-DD HH:MM:SS"`
}
type taskStatusInput struct {
	TaskID string `json:"task_id" jsonschema:"部署任务页显示的完整任务 ID"`
}
type historyInput struct {
	Name string `json:"name" jsonschema:"精确服务名称"`
}

var taskIDPattern = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,127}$")

var observationRoutes = map[string]string{
	"release_history": "/service/online-history",
	"deployment_task": "/system-task/deploy",
	"rollout_pods":    "/k8s/pods",
}

func addRolloutTools(server *mcp.Server, b *bridge.Server, scope setup.Settings) {
	query := func(ctx context.Context, resource, key, at string) (*mcp.CallToolResult, any, error) {
		if resource == "deployment_task" {
			if !taskIDPattern.MatchString(key) {
				return nil, nil, errors.New("任务 ID 格式无效")
			}
		} else {
			var err error
			key, err = opsflow.ValidateName(key)
			if err != nil {
				return nil, nil, err
			}
		}
		if resource == "rollout_pods" {
			t, err := time.Parse(time.DateTime, at)
			if err != nil || t.Format(time.DateTime) != at {
				return nil, nil, errors.New("请使用上线历史中显示的时间，格式为 YYYY-MM-DD HH:MM:SS")
			}
		}
		return callTool(ctx, b, bridge.Command{Action: "observe_rollout", Resource: resource, Name: key, ReleasedAt: at,
			AppID: scope.AppID, Namespace: scope.Namespace, Environment: scope.Environment, Origin: scope.Origin, Deadline: time.Now().Add(29 * time.Second).UnixMilli()}, scope.Origin)
	}
	mcp.AddTool(server, &mcp.Tool{Name: "opsflow_release_history", Description: "在安装时配置的范围内，按服务名称读取上线时间、镜像版本和配置版本。"}, func(ctx context.Context, _ *mcp.CallToolRequest, in historyInput) (*mcp.CallToolResult, any, error) {
		return query(ctx, "release_history", in.Name, "")
	})
	mcp.AddTool(server, &mcp.Tool{Name: "opsflow_deployment_task_status", Description: "按已知任务 ID 核对部署任务页的目标命名空间、状态和结果。"}, func(ctx context.Context, _ *mcp.CallToolRequest, in taskStatusInput) (*mcp.CallToolResult, any, error) {
		return query(ctx, "deployment_task", in.TaskID, "")
	})
	mcp.AddTool(server, &mcp.Tool{Name: "opsflow_verify_rollout_pods", Description: "按工作负载命名规则匹配 Pod，逐个核对创建时间相对上线时间的先后、状态和就绪数。"}, func(ctx context.Context, _ *mcp.CallToolRequest, in podCheckInput) (*mcp.CallToolResult, any, error) {
		return query(ctx, "rollout_pods", in.Name, in.ReleasedAt)
	})
}
