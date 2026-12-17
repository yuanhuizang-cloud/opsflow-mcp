package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/bridge"
)

const (
	maxFrameBytes      = 1 << 20
	chromeReplyTimeout = 35 * time.Second
)

func main() {
	log.SetOutput(os.Stderr)
	cfg, err := bridge.ReadConfig()
	if err != nil {
		log.Print(err)
		os.Exit(1)
	}
	client := &http.Client{Timeout: 25 * time.Second}
	for {
		request, err := http.NewRequest(http.MethodGet, cfg.URL+"/host/next", nil)
		if err != nil {
			log.Print(err)
			return
		}
		request.Header.Set("Authorization", "Bearer "+cfg.Token)
		response, err := client.Do(request)
		if err != nil {
			log.Print("MCP 桥接服务未响应")
			return
		}
		if response.StatusCode == http.StatusNoContent {
			_ = response.Body.Close()
			continue
		}
		if response.StatusCode != http.StatusOK {
			_ = response.Body.Close()
			log.Printf("桥接请求失败，状态码 %d", response.StatusCode)
			return
		}
		var command bridge.Command
		if err := json.NewDecoder(io.LimitReader(response.Body, maxFrameBytes)).Decode(&command); err != nil {
			_ = response.Body.Close()
			log.Print("桥接命令格式无效")
			return
		}
		_ = response.Body.Close()
		result, err := exchangeChrome(os.Stdin, os.Stdout, command, chromeReplyTimeout)
		if err != nil {
			log.Print(err)
			return
		}
		body, err := json.Marshal(result)
		if err != nil {
			return
		}
		post, err := http.NewRequest(http.MethodPost, cfg.URL+"/host/result", bytes.NewReader(body))
		if err != nil {
			return
		}
		post.Header.Set("Authorization", "Bearer "+cfg.Token)
		post.Header.Set("Content-Type", "application/json")
		posted, err := client.Do(post)
		if err != nil {
			log.Print("无法把页面结果传给 MCP")
			return
		}
		_ = posted.Body.Close()
		if posted.StatusCode != http.StatusNoContent {
			log.Printf("结果提交失败，状态码 %d", posted.StatusCode)
			return
		}
	}
}

func exchangeChrome(reader io.Reader, writer io.Writer, command bridge.Command, timeout time.Duration) (bridge.Result, error) {
	// Chrome 的标准输入输出管道可能永久阻塞。到期直接结束宿主进程，
	// 由扩展现有的 onDisconnect 重连逻辑重新拉起，避免留下阻塞 goroutine。
	watchdog := time.AfterFunc(timeout, func() {
		log.Printf("Chrome 扩展在 %s 内未完成回复，退出 Native Host 以触发自动重连", timeout)
		os.Exit(1)
	})
	defer watchdog.Stop()
	if err := writeFrame(writer, command); err != nil {
		return bridge.Result{}, fmt.Errorf("无法向 Chrome 发送桥接命令: %w", err)
	}
	for {
		var result bridge.Result
		if err := readFrame(reader, &result); err != nil {
			return bridge.Result{}, fmt.Errorf("读取 Chrome 扩展响应失败: %w", err)
		}
		if result.ID == command.ID {
			return result, nil
		}
		// 重连后页面可能补发旧结果；忽略旧编号，仍受同一个总超时约束。
	}
}

func readFrame(reader io.Reader, target any) error {
	var size uint32
	if err := binary.Read(reader, binary.LittleEndian, &size); err != nil {
		return err
	}
	if size == 0 || size > maxFrameBytes {
		return fmt.Errorf("native message size out of range: %d", size)
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(reader, data); err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

func writeFrame(writer io.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) == 0 || len(data) > maxFrameBytes {
		return fmt.Errorf("native message size out of range: %d", len(data))
	}
	if err := binary.Write(writer, binary.LittleEndian, uint32(len(data))); err != nil {
		return err
	}
	_, err = writer.Write(data)
	return err
}
