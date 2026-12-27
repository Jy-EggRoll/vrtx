package control

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"vrtx/internal/config"
)

const maxLogMessageBytes = 4096

// Server 在回环随机端口上提供核心控制接口。
type Server struct {
	backend Backend
	token   string
	ln      net.Listener
	http    *http.Server
	once    sync.Once
}

// NewServer 绑定 127.0.0.1 的随机端口并生成访问令牌。
func NewServer(backend Backend) (*Server, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("监听回环地址：%w", err)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		ln.Close()
		return nil, fmt.Errorf("生成访问令牌：%w", err)
	}
	s := &Server{backend: backend, token: hex.EncodeToString(raw), ln: ln}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/state", s.authorize(s.handleState))
	mux.HandleFunc("GET /v1/logs", s.authorize(s.handleLogs))
	mux.HandleFunc("POST /v1/config", s.authorize(s.handleConfig))
	mux.HandleFunc("POST /v1/autostart", s.authorize(s.handleAutoStart))
	mux.HandleFunc("POST /v1/rebuild", s.authorize(s.handleRebuild))
	mux.HandleFunc("POST /v1/bridge/register", s.authorize(s.handleBridgeRegister))
	mux.HandleFunc("POST /v1/bridge/remove", s.authorize(s.handleBridgeRemove))
	mux.HandleFunc("POST /v1/log", s.authorize(s.handleLog))
	mux.HandleFunc("POST /v1/restart", s.authorize(s.handleRestart))
	mux.HandleFunc("POST /v1/quit", s.authorize(s.handleQuit))
	s.http = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	return s, nil
}

// Start 在后台开始处理请求。
func (s *Server) Start() {
	go func() {
		_ = s.http.Serve(s.ln)
	}()
}

// Info 返回供发现文件写入的连接信息。
func (s *Server) Info(pid int) Info {
	addr, ok := s.ln.Addr().(*net.TCPAddr)
	if !ok {
		return Info{}
	}
	return Info{Port: addr.Port, Token: s.token, PID: pid}
}

// Shutdown 停止接受新请求并等待处理中的请求结束。
func (s *Server) Shutdown() {
	s.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.http.Shutdown(ctx)
		_ = s.ln.Close()
	})
}

func (s *Server) authorize(next http.HandlerFunc) http.HandlerFunc {
	want := []byte("Bearer " + s.token)
	return func(w http.ResponseWriter, r *http.Request) {
		got := []byte(r.Header.Get("Authorization"))
		if len(got) != len(want) || subtle.ConstantTimeCompare(got, want) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.backend.State())
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	var after uint64
	if raw := r.URL.Query().Get("after"); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "after 参数无效")
			return
		}
		after = parsed
	}
	writeJSON(w, http.StatusOK, s.backend.Logs(after))
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	var cfg config.Config
	if err := decodeJSON(r, &cfg); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	state, warning := s.backend.ApplyConfig(cfg)
	writeJSON(w, http.StatusOK, ApplyResult{State: state, Warning: warning})
}

func (s *Server) handleAutoStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		On bool `json:"on"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	state, err := s.backend.SetAutoStart(body.On)
	if err != nil {
		writeError(w, http.StatusInternalServerError, sanitizeError(err))
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleRebuild(w http.ResponseWriter, _ *http.Request) {
	if err := s.backend.Rebuild(); err != nil {
		writeError(w, http.StatusInternalServerError, sanitizeError(err))
		return
	}
	writeJSON(w, http.StatusOK, s.backend.State())
}

func (s *Server) handleBridgeRegister(w http.ResponseWriter, _ *http.Request) {
	if err := s.backend.RegisterBridge(); err != nil {
		writeError(w, http.StatusInternalServerError, sanitizeError(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleBridgeRemove(w http.ResponseWriter, _ *http.Request) {
	if err := s.backend.RemoveBridge(); err != nil {
		writeError(w, http.StatusInternalServerError, sanitizeError(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLog(w http.ResponseWriter, r *http.Request) {
	var body LogRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.Message == "" {
		writeError(w, http.StatusBadRequest, "日志内容不能为空")
		return
	}
	if len(body.Message) > maxLogMessageBytes {
		writeError(w, http.StatusBadRequest, "日志内容过长")
		return
	}
	s.backend.Log(body.Level, body.Message)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRestart(w http.ResponseWriter, _ *http.Request) {
	s.backend.RequestRestart()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleQuit(w http.ResponseWriter, _ *http.Request) {
	s.backend.RequestQuit()
	w.WriteHeader(http.StatusNoContent)
}

func decodeJSON(r *http.Request, out any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("请求内容无效：%w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, ErrorResponse{Error: msg})
}
