package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/bridge"
	"github.com/yuanhuizang-cloud/opsflow-mcp/internal/setup"
)

func grantFixture(t *testing.T) setup.DraftGrant {
	t.Helper()
	dir := t.TempDir()
	for _, key := range []string{"HOME", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(key, dir)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	base = filepath.Join(base, "OpsFlowMCP-Desktop")
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	scope := setup.Settings{Scope: setup.Scope{AppID: "1", Environment: "test", Namespace: "demo"}, Origin: "https://opsflow.example.invalid"}
	b, _ := json.Marshal(scope)
	if err := os.WriteFile(filepath.Join(base, "scope.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	g, err := setup.LoadDraftGrant(scope)
	if g == nil || g.Name != "" || err != nil {
		t.Fatal("默认应按名称选择服务", err)
	}
	if err := setup.Run([]string{"--enable-drafts", "demo-api", "12"}); err != nil {
		t.Fatal(err)
	}
	g, err = setup.LoadDraftGrant(scope)
	if err != nil || g == nil {
		t.Fatal("授权不可用", err)
	}
	return *g
}

type draftBrowser func(bridge.Command) (bridge.Result, error)

func (b draftBrowser) Call(_ context.Context, c bridge.Command) (bridge.Result, error) { return b(c) }

func TestDraftUnknownAndRecovery(t *testing.T) {
	g := grantFixture(t)
	count := 0
	b := draftBrowser(func(c bridge.Command) (bridge.Result, error) {
		r := bridge.Result{URL: g.Origin + "/service/config?appId=1&env=test&namespace=demo"}
		switch c.Action {
		case "prepare_draft":
			r.Text = "ready 12 4"
		case "create_draft":
			count++
			return r, errors.New("连接中断")
		case "draft_status":
			if c.Baseline != "" {
				t.Fatal("重试查询不应依赖创建时的基线")
			}
			r.Text = "found 8"
		case "draft_conflicts":
			r.Text = "conflict 8"
		default:
			t.Fatal(c.Action)
		}
		return r, nil
	})
	v := 4
	in := draftInput{Operation: "create", OperationID: "change-0001", ExpectedVersion: &v}
	if _, err := serviceDraft(context.Background(), b, g, in); err == nil || !strings.Contains(err.Error(), "待核对") {
		t.Fatal(err)
	}
	if msg, err := serviceDraft(context.Background(), b, g, in); err != nil || !strings.Contains(msg, "v8") || count != 1 {
		t.Fatal(msg, err, count)
	}
	in.Operation = "check_conflicts"
	if msg, err := serviceDraft(context.Background(), b, g, in); err != nil || !strings.Contains(msg, "检测到冲突") {
		t.Fatal(msg, err)
	}
	if err := setup.Run([]string{"--disable-drafts"}); err != nil {
		t.Fatal(err)
	}
	if _, err := serviceDraft(context.Background(), nil, g, in); err == nil {
		t.Fatal("撤销后仍可用")
	}
}

func TestDraftScopeAndAtomicClaim(t *testing.T) {
	g := grantFixture(t)
	var mu sync.Mutex
	count := 0
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			first, err := g.ClaimDraft("change-0002")
			if err != nil {
				t.Error(err)
			}
			if first {
				mu.Lock()
				count++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if count != 1 {
		t.Fatal(count)
	}
	b := draftBrowser(func(c bridge.Command) (bridge.Result, error) {
		if c.Action != "prepare_draft" {
			t.Fatal("范围错配后仍然执行")
		}
		return bridge.Result{URL: g.Origin + "/service/config?appId=1&env=test&namespace=demo&namespace=other", Text: "ready"}, nil
	})
	if _, err := serviceDraft(context.Background(), b, g, draftInput{Operation: "status", OperationID: "change-0002"}); err == nil {
		t.Fatal("重复范围参数")
	}
	if err := setup.Run([]string{"--enable-drafts", "other", "13"}); err != nil {
		t.Fatal(err)
	}
	if _, err := serviceDraft(context.Background(), nil, g, draftInput{Operation: "status", OperationID: "change-0002"}); err == nil {
		t.Fatal("旧实例仍可操作旧服务")
	}
}

func TestDraftBindingAndDefaultResolution(t *testing.T) {
	g := grantFixture(t)
	ctx := context.Background()
	input := draftInput{Name: "another", Operation: "create", OperationID: "change-0021"}
	if _, err := serviceDraft(ctx, nil, g, input); err == nil {
		t.Fatal("旧绑定放行其他服务")
	}
	if err := setup.Run([]string{"--enable-drafts"}); err != nil {
		t.Fatal(err)
	}
	policy, err := setup.LoadDraftGrant(g.Settings)
	if err != nil || policy == nil {
		t.Fatal(err)
	}
	reply := "ready 12 5"
	creates := 0
	browser := draftBrowser(func(c bridge.Command) (bridge.Result, error) {
		r := bridge.Result{URL: g.Origin + "/service/config?appId=1&env=test&namespace=demo", Text: reply}
		if c.Action == "create_draft" {
			creates++
			if c.ServiceID != "12" || c.Baseline != "5" || c.Name != "another" || !c.MatchName {
				t.Fatalf("错误目标 %+v", c)
			}
			r.Text = "found 6"
		}
		return r, nil
	})
	v := 4
	input.ExpectedVersion = &v
	if _, err := serviceDraft(ctx, browser, *policy, input); err == nil {
		t.Fatal("旧基线被接受")
	}
	input.ExpectedVersion = nil
	if _, err := serviceDraft(ctx, browser, *policy, input); err != nil {
		t.Fatal(err)
	}
	reply = "ready 13 5"
	if _, err := serviceDraft(ctx, browser, *policy, input); err == nil || creates != 1 {
		t.Fatal("服务重建后重复创建", err)
	}
}
