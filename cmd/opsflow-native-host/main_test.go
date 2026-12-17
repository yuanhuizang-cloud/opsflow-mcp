package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/bridge"
)

func TestNativeFrameRoundTrip(t *testing.T) {
	want := bridge.Result{ID: "abc", URL: "http://opsflow.example.invalid/k8s/pods", Text: "Running"}
	var buffer bytes.Buffer
	if err := writeFrame(&buffer, want); err != nil {
		t.Fatalf("writeFrame: %v", err)
	}
	var got bridge.Result
	if err := readFrame(&buffer, &got); err != nil {
		t.Fatalf("readFrame: %v", err)
	}
	if got != want {
		t.Fatalf("round trip = %#v, want %#v", got, want)
	}
}

func TestExchangeChromeSkipsStaleResults(t *testing.T) {
	var input, output bytes.Buffer
	want := bridge.Result{ID: "current", Text: "本次结果"}
	for _, result := range []bridge.Result{{ID: "expired", Text: "旧结果"}, want} {
		if err := writeFrame(&input, result); err != nil {
			t.Fatal(err)
		}
	}
	command := bridge.Command{ID: "current", Action: "query", Resource: "pods"}
	got, err := exchangeChrome(&input, &output, command, time.Second)
	if err != nil || got != want {
		t.Fatalf("回复 = %+v，错误 = %v，预期 %+v", got, err, want)
	}
	var sent bridge.Command
	if err := readFrame(&output, &sent); err != nil || sent != command {
		t.Fatalf("发送的命令 = %+v，错误 = %v", sent, err)
	}
}

func TestExchangeChromeReadFailure(t *testing.T) {
	_, err := exchangeChrome(bytes.NewReader(nil), io.Discard, bridge.Command{ID: "current"}, time.Second)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("预期读取失败，实际 %v", err)
	}
}

func TestExchangeChromeWatchdog(t *testing.T) {
	for _, scenario := range []string{"read", "write", "completed"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestExchangeChromeHelperProcess$")
			cmd.Env = append(os.Environ(), "OPSFLOW_WATCHDOG_TEST="+scenario)
			output, err := cmd.CombinedOutput()
			if ctx.Err() != nil {
				t.Fatalf("看门狗未及时结束进程: %v", ctx.Err())
			}
			if scenario == "completed" {
				if err != nil {
					t.Fatalf("已完成请求的定时器未清理: %v\n%s", err, output)
				}
				return
			}
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 || !strings.Contains(string(output), "退出 Native Host") {
				t.Fatalf("预期超时退出并说明原因，实际 %v\n%s", err, output)
			}
		})
	}
}

func TestExchangeChromeHelperProcess(t *testing.T) {
	scenario := os.Getenv("OPSFLOW_WATCHDOG_TEST")
	if scenario == "" {
		return
	}
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	command := bridge.Command{ID: "current", Action: "query"}
	switch scenario {
	case "read":
		_, _ = exchangeChrome(reader, io.Discard, command, 100*time.Millisecond)
	case "write":
		_, _ = exchangeChrome(bytes.NewReader(nil), writer, command, 100*time.Millisecond)
	case "completed":
		var input bytes.Buffer
		if err := writeFrame(&input, bridge.Result{ID: command.ID}); err != nil {
			t.Fatal(err)
		}
		if _, err := exchangeChrome(&input, io.Discard, command, 100*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		// 超过请求期限后仍正常存活，证明成功路径已停止看门狗。
		time.Sleep(200 * time.Millisecond)
		return
	default:
		t.Fatal("未知测试场景")
	}
	t.Fatal("阻塞的 Chrome 通道不应正常返回")
}

func TestReadFrameRejectsOversizedMessage(t *testing.T) {
	var buffer bytes.Buffer
	if err := binary.Write(&buffer, binary.LittleEndian, uint32(maxFrameBytes+1)); err != nil {
		t.Fatal(err)
	}
	var result bridge.Result
	if err := readFrame(&buffer, &result); err == nil {
		t.Fatal("expected oversized frame to fail")
	}
}
