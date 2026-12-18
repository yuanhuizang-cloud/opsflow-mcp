package bridge

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxMessageBytes    = 1 << 20
	hostLease          = 40 * time.Second
	hostConnectTimeout = 5 * time.Second
)

type Config struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

type Command struct {
	Container   string `json:"container,omitempty"`
	MatchName   bool   `json:"match_name,omitempty"`
	ReleasedAt  string `json:"released_at,omitempty"`
	Origin      string `json:"origin,omitempty"`
	ServiceID   string `json:"service_id,omitempty"`
	Baseline    string `json:"baseline,omitempty"`
	OperationID string `json:"operation_id,omitempty"`
	Deadline    int64  `json:"deadline,omitempty"`
	ID          string `json:"id"`
	Action      string `json:"action"`
	Resource    string `json:"resource,omitempty"`
	Namespace   string `json:"namespace,omitempty"`
	Name        string `json:"name,omitempty"`
	Query       string `json:"query,omitempty"`
	TimeRange   string `json:"time_range,omitempty"`
	MaxRows     int    `json:"max_rows,omitempty"`
	AppID       string `json:"app_id,omitempty"`
	Environment string `json:"environment,omitempty"`
}

type Result struct {
	VerifiedConfigMap string `json:"verified_configmap,omitempty"`
	ID                string `json:"id"`
	URL               string `json:"url,omitempty"`
	Text              string `json:"text,omitempty"`
	Error             string `json:"error,omitempty"`
}

type pendingCommand struct {
	command  Command
	done     <-chan struct{}
	response chan Result
}

type Server struct {
	mu           sync.Mutex
	owner        atomic.Bool
	bgCtx        context.Context
	config       Config
	remote       Config
	configDir    string
	commands     chan *pendingCommand
	pending      map[string]*pendingCommand
	hostLastSeen time.Time
	hostChanged  chan struct{}
	listener     net.Listener
	httpServer   *http.Server
	client       *http.Client
}

func New() *Server {
	return NewWithDir("")
}

func NewWithDir(dir string) *Server {
	return &Server{
		configDir:   dir,
		commands:    make(chan *pendingCommand, 16),
		pending:     make(map[string]*pendingCommand),
		hostChanged: make(chan struct{}),
		client:      &http.Client{Timeout: 50 * time.Second},
	}
}

func ConfigPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "OpsFlowMCP-Desktop", "bridge.json"), nil
}

func ReadConfig() (Config, error) {
	path, err := ConfigPath()
	if err != nil {
		return Config{}, err
	}
	return ReadConfigFile(path)
}

func ReadConfigFile(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("读取本机桥接配置 %s: %w", path, err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("解析本机桥接配置: %w", err)
	}
	if !strings.HasPrefix(cfg.URL, "http://127.0.0.1:") || cfg.Token == "" {
		return Config{}, errors.New("本机桥接配置不完整或地址不在回环接口")
	}
	return cfg, nil
}

func (s *Server) configPath() (string, error) {
	if s.configDir != "" {
		return filepath.Join(s.configDir, "bridge.json"), nil
	}
	return ConfigPath()
}

func (s *Server) remoteConfig() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.remote
}

func (s *Server) setRemote(cfg Config) {
	s.mu.Lock()
	s.remote = cfg
	s.mu.Unlock()
}

func (s *Server) Start(ctx context.Context) (bool, error) {
	s.bgCtx = ctx
	configPath, err := s.configPath()
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		return false, fmt.Errorf("创建本机桥接目录: %w", err)
	}
	unlock, err := acquireInstanceLock(filepath.Join(filepath.Dir(configPath), "bridge.lock"))
	if err != nil {
		if errors.Is(err, ErrInstanceAlreadyRunning) {
			cfg, readErr := ReadConfigFile(configPath)
			if readErr != nil {
				return false, fmt.Errorf("检测到已有 Opsflow 桥接实例，但读取其配置失败: %w", readErr)
			}
			s.owner.Store(false)
			s.setRemote(cfg)
			return false, nil
		}
		return false, fmt.Errorf("锁定本机浏览器桥接: %w", err)
	}
	if err := s.startOwner(unlock); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Server) startOwner(unlock func() error) error {
	var releaseOnce sync.Once
	release := func() {
		releaseOnce.Do(func() { _ = unlock() })
	}
	started := false
	defer func() {
		if !started {
			release()
		}
	}()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("启动本机桥接监听器: %w", err)
	}
	s.listener = listener
	token, err := randomToken()
	if err != nil {
		_ = listener.Close()
		return err
	}
	s.config = Config{URL: "http://" + listener.Addr().String(), Token: token}
	if err := s.writeConfig(s.config); err != nil {
		_ = listener.Close()
		return err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /host/next", s.handleNext)
	mux.HandleFunc("POST /host/result", s.handleResult)
	mux.HandleFunc("POST /client/command", s.handleClientCommand)
	mux.HandleFunc("GET /health", s.handleHealth)
	s.httpServer = &http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second}
	go func() {
		<-s.bgCtx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = s.httpServer.Shutdown(shutdownCtx)
		_ = s.removeConfigIfOwned(s.config)
		release()
	}()
	go func() { _ = s.httpServer.Serve(listener) }()
	started = true
	s.owner.Store(true)
	return nil
}

func (s *Server) tryTakeover() error {
	if s.bgCtx == nil {
		return errors.New("桥接生命周期未初始化")
	}
	configPath, err := s.configPath()
	if err != nil {
		return err
	}
	unlock, err := acquireInstanceLock(filepath.Join(filepath.Dir(configPath), "bridge.lock"))
	if err != nil {
		if errors.Is(err, ErrInstanceAlreadyRunning) {
			if cfg, readErr := ReadConfigFile(configPath); readErr == nil {
				s.setRemote(cfg)
			}
			return ErrInstanceAlreadyRunning
		}
		return err
	}
	return s.startOwner(unlock)
}

func (s *Server) Call(ctx context.Context, command Command) (Result, error) {
	if s.owner.Load() {
		return s.enqueue(ctx, command)
	}
	result, err := s.callRemote(ctx, command)
	if err == nil {
		return result, nil
	}
	// 桥接所有者可能已退出：尝试接管。接管失败则返回原错误，由下一次调用重试。
	if command.Action != "create_draft" && s.tryTakeover() == nil {
		return s.enqueue(ctx, command)
	}
	return result, err
}

func (s *Server) enqueue(ctx context.Context, command Command) (Result, error) {
	if command.ID == "" {
		id, err := randomToken()
		if err != nil {
			return Result{}, err
		}
		command.ID = id[:24]
	}
	request := &pendingCommand{command: command, done: ctx.Done(), response: make(chan Result, 1)}
	waitForHost := time.NewTimer(hostConnectTimeout)
	defer waitForHost.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		s.mu.Lock()
		if s.hostConnectedLocked() {
			if _, exists := s.pending[command.ID]; exists {
				s.mu.Unlock()
				return Result{}, errors.New("桥接请求编号重复")
			}
			s.pending[command.ID] = request
			s.mu.Unlock()
			break
		}
		changed := s.hostChanged
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return Result{}, fmt.Errorf("Opsflow 浏览器桥接未连接或已失联: %w", ctx.Err())
		case <-waitForHost.C:
			return Result{}, errors.New("Opsflow 浏览器桥接未连接或已失联；请确认 Chrome 扩展运行并打开 Opsflow 页面")
		case <-changed:
		}
	}
	defer s.removePending(command.ID, request)
	select {
	case s.commands <- request:
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
	select {
	case result := <-request.response:
		if result.Error != "" {
			return result, errors.New(result.Error)
		}
		return result, nil
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
}

func (s *Server) handleClientCommand(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	defer r.Body.Close()
	var command Command
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMessageBytes)).Decode(&command); err != nil {
		http.Error(w, "invalid command", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
	defer cancel()
	result, err := s.enqueue(ctx, command)
	if err != nil {
		writeJSON(w, Result{ID: command.ID, Error: err.Error()})
		return
	}
	writeJSON(w, result)
}

func (s *Server) callRemote(ctx context.Context, command Command) (Result, error) {
	cfg := s.remoteConfig()
	if cfg.URL == "" || cfg.Token == "" {
		return Result{}, errors.New("本机桥接配置不可用")
	}
	body, err := json.Marshal(command)
	if err != nil {
		return Result{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL+"/client/command", bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("连接本机桥接服务失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return Result{}, errors.New("本机桥接令牌不匹配；请重启所有 Opsflow MCP 实例后重试")
	}
	if resp.StatusCode != http.StatusOK {
		return Result{}, fmt.Errorf("本机桥接服务返回状态码 %d", resp.StatusCode)
	}
	var result Result
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxMessageBytes)).Decode(&result); err != nil {
		return Result{}, fmt.Errorf("解析本机桥接响应失败: %w", err)
	}
	if result.Error != "" {
		return result, errors.New(result.Error)
	}
	return result, nil
}

func (s *Server) removePending(id string, request *pendingCommand) {
	s.mu.Lock()
	if s.pending[id] == request {
		delete(s.pending, id)
	}
	s.mu.Unlock()
}

// 以下两个方法由持有 mu 的调用方使用。轮询、命令发出和结果返回都会续期。
func (s *Server) hostConnectedLocked() bool {
	return !s.hostLastSeen.IsZero() && time.Since(s.hostLastSeen) < hostLease
}

func (s *Server) markHostSeenLocked() {
	s.hostLastSeen = time.Now()
	close(s.hostChanged)
	s.hostChanged = make(chan struct{})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	connected := s.hostConnectedLocked()
	s.mu.Unlock()
	if !connected {
		http.Error(w, "browser bridge unavailable", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) authorized(r *http.Request) bool {
	return r.Header.Get("Authorization") == "Bearer "+s.config.Token
}

func (s *Server) handleNext(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	s.markHostSeenLocked()
	s.mu.Unlock()
	pollTimeout := time.NewTimer(20 * time.Second)
	defer pollTimeout.Stop()
	for {
		select {
		case request := <-s.commands:
			// 超时调用仍可能留在有界队列中，恢复后不再让旧请求导航浏览器。
			select {
			case <-request.done:
				continue
			default:
			}
			s.mu.Lock()
			current := s.pending[request.command.ID] == request
			if current {
				s.markHostSeenLocked()
			}
			s.mu.Unlock()
			if !current {
				continue
			}
			writeJSON(w, request.command)
			return
		case <-r.Context().Done():
			return
		case <-pollTimeout.C:
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
}

func (s *Server) handleResult(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	defer r.Body.Close()
	var result Result
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMessageBytes)).Decode(&result); err != nil {
		http.Error(w, "invalid result", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.markHostSeenLocked()
	request := s.pending[result.ID]
	delete(s.pending, result.ID)
	s.mu.Unlock()
	if request != nil {
		request.response <- result
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func (s *Server) writeConfig(cfg Config) error {
	path, err := s.configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("创建本机桥接目录: %w", err)
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("写入本机桥接配置: %w", err)
	}
	return nil
}

func (s *Server) removeConfigIfOwned(cfg Config) error {
	path, err := s.configPath()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var current Config
	if err := json.Unmarshal(data, &current); err != nil {
		return err
	}
	if current.Token == cfg.Token {
		return os.Remove(path)
	}
	return nil
}

func randomToken() (string, error) {
	data := make([]byte, 32)
	if _, err := rand.Read(data); err != nil {
		return "", fmt.Errorf("生成本机桥接令牌: %w", err)
	}
	return hex.EncodeToString(data), nil
}
