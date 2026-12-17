package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSecondServerReusesExistingBridge(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	first := NewWithDir(dir)
	owner, err := first.Start(ctx)
	if err != nil {
		t.Fatalf("start first server: %v", err)
	}
	if !owner {
		t.Fatal("first server should own the bridge")
	}

	second := NewWithDir(dir)
	owner, err = second.Start(ctx)
	if err != nil {
		t.Fatalf("start second server: %v", err)
	}
	if owner {
		t.Fatal("second server should reuse the existing bridge, not own it")
	}
	if second.remoteConfig().URL != first.config.URL || second.remoteConfig().Token != first.config.Token {
		t.Fatalf("second server remote = %+v, want first server config %+v", second.remoteConfig(), first.config)
	}
}

func TestHealthDetectsHostLossAndRecovery(t *testing.T) {
	s := New()
	s.config.Token = "test-token"
	checkHealth := func(want int) {
		t.Helper()
		response := httptest.NewRecorder()
		s.handleHealth(response, httptest.NewRequest(http.MethodGet, "/health", nil))
		if response.Code != want {
			t.Fatalf("健康状态 = %d，预期 %d", response.Code, want)
		}
	}
	checkHealth(http.StatusServiceUnavailable)
	s.mu.Lock()
	s.markHostSeenLocked()
	s.mu.Unlock()
	checkHealth(http.StatusNoContent)
	s.mu.Lock()
	s.hostLastSeen = time.Now().Add(-hostLease - time.Second)
	s.mu.Unlock()
	checkHealth(http.StatusServiceUnavailable)
	// 即使上一个调用已超时，合法宿主重新回传也表示通道已恢复。
	r := httptest.NewRequest(http.MethodPost, "/host/result", bytes.NewBufferString(`{"id":"expired"}`))
	r.Header.Set("Authorization", "Bearer test-token")
	s.handleResult(httptest.NewRecorder(), r)
	checkHealth(http.StatusNoContent)
}

func TestHostSkipsCanceledCommandBeforeCallerCleanup(t *testing.T) {
	s := New()
	s.config.Token = "test-token"
	expiredCtx, cancelExpired := context.WithCancel(context.Background())
	cancelExpired()
	expired := &pendingCommand{
		command: Command{ID: "expired", Resource: "pods"},
		done:    expiredCtx.Done(), response: make(chan Result, 1),
	}
	live := &pendingCommand{
		command:  Command{ID: "live", Resource: "services"},
		response: make(chan Result, 1),
	}
	// 故意保留 pending，覆盖调用方尚未来得及清理的取消竞态。
	s.pending[expired.command.ID] = expired
	s.pending[live.command.ID] = live
	s.commands <- expired
	s.commands <- live
	r := httptest.NewRequest(http.MethodGet, "/host/next", nil)
	r.Header.Set("Authorization", "Bearer test-token")
	w := httptest.NewRecorder()
	s.handleNext(w, r)
	var got Command
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.ID != "live" {
		t.Fatalf("应跳过已取消命令，实际 %+v，错误 %v", got, err)
	}
}

func TestCanceledCallDoesNotReplayWhenIDIsReused(t *testing.T) {
	s := New()
	s.config.Token = "test-token"
	s.mu.Lock()
	s.markHostSeenLocked()
	s.mu.Unlock()
	callCtx, cancelCall := context.WithCancel(context.Background())
	defer cancelCall()
	callDone := make(chan error, 1)
	go func() {
		_, err := s.enqueue(callCtx, Command{ID: "reused", Resource: "pods"})
		callDone <- err
	}()
	var expired *pendingCommand
	select {
	case expired = <-s.commands:
	case <-time.After(time.Second):
		t.Fatal("请求未入队")
	}
	cancelCall()
	select {
	case err := <-callDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("取消错误 = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("取消未结束调用")
	}
	if len(s.pending) != 0 {
		t.Fatal("取消请求未清理")
	}
	live := &pendingCommand{command: Command{ID: "reused", Resource: "services"}, response: make(chan Result, 1)}
	s.pending["reused"] = live
	s.commands <- expired
	s.commands <- live
	r := httptest.NewRequest(http.MethodGet, "/host/next", nil)
	r.Header.Set("Authorization", "Bearer test-token")
	w := httptest.NewRecorder()
	s.handleNext(w, r)
	var got Command
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Resource != "services" {
		t.Fatalf("旧请求不应冒用新编号，实际 %+v，错误 %v", got, err)
	}
}

func TestDisconnectedHostWaitCanBeCanceledAndReconnected(t *testing.T) {
	s := New()
	s.config.Token = "test-token"
	s.hostLastSeen = time.Now().Add(-hostLease - time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := s.enqueue(ctx, Command{ID: "expired"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("失联等待应响应取消，实际 %v", err)
	}
	if len(s.commands) != 0 || len(s.pending) != 0 {
		t.Fatal("失联调用不应留在队列中")
	}
	// 新调用在宿主重新轮询后可以继续，不需要重启 MCP 所有者。
	ctx, cancel = context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	callDone := make(chan error, 1)
	go func() {
		result, err := s.enqueue(ctx, Command{ID: "recovered"})
		if err == nil && result.Text != "恢复成功" {
			err = errors.New("结果不匹配")
		}
		callDone <- err
	}()
	r := httptest.NewRequest(http.MethodGet, "/host/next", nil).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer test-token")
	w := httptest.NewRecorder()
	s.handleNext(w, r)
	var got Command
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.ID != "recovered" {
		t.Fatalf("重连后未收到新请求: %+v，%v", got, err)
	}
	r = httptest.NewRequest(http.MethodPost, "/host/result", bytes.NewBufferString(`{"id":"recovered","text":"恢复成功"}`))
	r.Header.Set("Authorization", "Bearer test-token")
	s.handleResult(httptest.NewRecorder(), r)
	select {
	case err := <-callDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("重连调用未完成")
	}
}

func TestClientCommandRoundTripThroughOwner(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ownerServer := NewWithDir(dir)
	ok, err := ownerServer.Start(ctx)
	if err != nil || !ok {
		t.Fatalf("start owner: owner=%v err=%v", ok, err)
	}
	clientServer := NewWithDir(dir)
	ok, err = clientServer.Start(ctx)
	if err != nil || ok {
		t.Fatalf("start client: owner=%v err=%v", ok, err)
	}

	// 模拟 Native Messaging Host：从所有者拉取命令。
	commandCh := make(chan Command, 1)
	hostErr := make(chan error, 1)
	go func() {
		req, err := http.NewRequest(http.MethodGet, ownerServer.config.URL+"/host/next", nil)
		if err != nil {
			hostErr <- err
			return
		}
		req.Header.Set("Authorization", "Bearer "+ownerServer.config.Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			hostErr <- err
			return
		}
		defer resp.Body.Close()
		var command Command
		if err := json.NewDecoder(resp.Body).Decode(&command); err != nil {
			hostErr <- err
			return
		}
		commandCh <- command
	}()

	// 复用实例经远程调用向所有者提交命令。
	resultCh := make(chan Result, 1)
	callErr := make(chan error, 1)
	go func() {
		result, err := clientServer.Call(ctx, Command{Action: "query", Resource: "pods", Namespace: "team-example"})
		if err != nil {
			callErr <- err
			return
		}
		resultCh <- result
	}()

	var command Command
	select {
	case command = <-commandCh:
	case err := <-hostErr:
		t.Fatalf("host fetch: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("host did not receive command in time")
	}
	if command.Action != "query" || command.Resource != "pods" {
		t.Fatalf("unexpected command: %+v", command)
	}

	// 模拟 Native Messaging Host 回传结果。
	body, err := json.Marshal(Result{ID: command.ID, Text: "pods result"})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, ownerServer.config.URL+"/host/result", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+ownerServer.config.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	select {
	case result := <-resultCh:
		if result.Text != "pods result" {
			t.Fatalf("result text = %q, want %q", result.Text, "pods result")
		}
	case err := <-callErr:
		t.Fatalf("client call: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("client did not receive result in time")
	}
}

func TestClientCallWithoutHostReturnsError(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ownerServer := NewWithDir(dir)
	ok, err := ownerServer.Start(ctx)
	if err != nil || !ok {
		t.Fatalf("start owner: owner=%v err=%v", ok, err)
	}
	clientServer := NewWithDir(dir)
	ok, err = clientServer.Start(ctx)
	if err != nil || ok {
		t.Fatalf("start client: owner=%v err=%v", ok, err)
	}

	callCtx, callCancel := context.WithTimeout(ctx, time.Second)
	defer callCancel()
	if _, err := clientServer.Call(callCtx, Command{Action: "query", Resource: "pods"}); err == nil {
		t.Fatal("expected error when host is not connected and context times out")
	}
}

func TestClientTakesOverAfterOwnerExits(t *testing.T) {
	dir := t.TempDir()
	ownerCtx, ownerCancel := context.WithCancel(context.Background())
	clientCtx, clientCancel := context.WithCancel(context.Background())
	defer clientCancel()

	ownerServer := NewWithDir(dir)
	ok, err := ownerServer.Start(ownerCtx)
	if err != nil || !ok {
		t.Fatalf("start owner: owner=%v err=%v", ok, err)
	}
	clientServer := NewWithDir(dir)
	ok, err = clientServer.Start(clientCtx)
	if err != nil || ok {
		t.Fatalf("start client: owner=%v err=%v", ok, err)
	}

	// 所有者退出：释放文件锁并移除桥接配置。
	ownerCancel()

	// 客户端在下一次调用时会尝试接管；这里直接驱动接管逻辑直到成功。
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if clientServer.tryTakeover() == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !clientServer.owner.Load() {
		t.Fatal("client should take over the bridge after owner exits")
	}
}
