package setup

import (
	"fmt"
	"net/http"
	"time"

	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/bridge"
)

func health() error {
	cfg, err := bridge.ReadConfig()
	if err != nil {
		return fmt.Errorf("尚未发现桥接，请先在 AI 客户端连接 MCP")
	}
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(cfg.URL + "/health")
	if err != nil {
		return fmt.Errorf(" MCP 未响应，请重新连接客户端")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("MCP 已运行，Chrome 宿主未连接，请检查扩展、宿主注册和页面刷新")
	}
	fmt.Println("MCP 与 Chrome 宿主已连接。请继续用 services 查询核对登录状态和个人范围。")
	return nil
}
