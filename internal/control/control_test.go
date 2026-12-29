package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vrtx/internal/config"
	"vrtx/internal/logbuf"
)

func newAuthedRequest(ctx context.Context, client *Client, method, path string, body []byte) (*http.Request, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, client.base+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+client.token)
	return req, nil
}

type fakeBackend struct {
	mu sync.Mutex

	state          State
	logs           Logs
	applyWarning   string
	applyCount     int
	lastApplied    config.Config
	autoStartErr   error
	autoStartCalls int
	rebuildErr     error
	bridgeErr      error
	rebuilds       int
	registers      int
	removes        int
	restarts       int
	quits          int
	lastLogLevel   string
	lastLogMsg     string

	stateGate      <-chan struct{}
	stateEntered   chan struct{}
	rebuildGate    <-chan struct{}
	rebuildEntered chan struct{}
}

func (f *fakeBackend) State() State {
	f.mu.Lock()
	gate, entered := f.stateGate, f.stateEntered
	f.mu.Unlock()
	if entered != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
	}
	if gate != nil {
		<-gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}

func (f *fakeBackend) Logs(after uint64) Logs {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.logs
}

func (f *fakeBackend) ApplyConfig(cfg config.Config) (State, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.applyCount++
	f.lastApplied = cfg
	f.state.Config = cfg
	return f.state, f.applyWarning
}

func (f *fakeBackend) SetAutoStart(on bool) (State, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.autoStartCalls++
	if f.autoStartErr != nil {
		return f.state, f.autoStartErr
	}
	f.state.AutoStart = on
	return f.state, nil
}

func (f *fakeBackend) Rebuild() error {
	f.mu.Lock()
	f.rebuilds++
	gate, entered := f.rebuildGate, f.rebuildEntered
	f.mu.Unlock()
	if entered != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
	}
	if gate != nil {
		<-gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rebuildErr
}

func (f *fakeBackend) RegisterBridge() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.registers++
	return f.bridgeErr
}

func (f *fakeBackend) RemoveBridge() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removes++
	return f.bridgeErr
}

func (f *fakeBackend) Log(level, message string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastLogLevel, f.lastLogMsg = level, message
}

func (f *fakeBackend) RequestRestart() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restarts++
}

func (f *fakeBackend) RequestQuit() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.quits++
}

func isolateTemp(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)
}

func startTestServer(t *testing.T, backend Backend) (*Server, *Client) {
	t.Helper()
	srv, err := NewServer(backend)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	srv.Start()
	t.Cleanup(srv.Shutdown)
	return srv, NewClient(srv.Info(os.Getpid()))
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestServerClientRoundTrip(t *testing.T) {
	backend := &fakeBackend{
		state: State{Config: *config.Default(), AutoStart: true},
		logs:  Logs{Entries: []logbuf.Entry{{Level: "info", Msg: "hello", Seq: 1}}, LastSeq: 1},
	}
	_, client := startTestServer(t, backend)
	ctx := testContext(t)

	st, err := client.State(ctx)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if !st.AutoStart || st.Config.IntervalSeconds != 1 {
		t.Fatalf("state = %+v", st)
	}

	logs, err := client.Logs(ctx, 0)
	if err != nil {
		t.Fatalf("logs: %v", err)
	}
	if len(logs.Entries) != 1 || logs.Entries[0].Msg != "hello" || logs.LastSeq != 1 {
		t.Fatalf("logs = %+v", logs)
	}

	next := *config.Default()
	next.Watch = false
	backend.applyWarning = "磁盘只读"
	result, err := client.ApplyConfig(ctx, next)
	if err != nil {
		t.Fatalf("apply config: %v", err)
	}
	if backend.applyCount != 1 || backend.lastApplied.Watch || result.Warning != "磁盘只读" || result.State.Config.Watch {
		t.Fatalf("apply result = %+v, backend = %+v", result, backend)
	}

	st, err = client.SetAutoStart(ctx, false)
	if err != nil {
		t.Fatalf("set autostart: %v", err)
	}
	if st.AutoStart {
		t.Fatal("autostart not updated")
	}

	if err := client.Rebuild(ctx); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if err := client.RegisterBridge(ctx); err != nil {
		t.Fatalf("register bridge: %v", err)
	}
	if err := client.RemoveBridge(ctx); err != nil {
		t.Fatalf("remove bridge: %v", err)
	}
	if err := client.Log(ctx, "warn", "检查更新失败"); err != nil {
		t.Fatalf("log: %v", err)
	}
	if err := client.Restart(ctx); err != nil {
		t.Fatalf("restart: %v", err)
	}
	if err := client.Quit(ctx); err != nil {
		t.Fatalf("quit: %v", err)
	}
	if backend.rebuilds != 1 || backend.registers != 1 || backend.removes != 1 {
		t.Fatalf("operation counts = %+v", backend)
	}
	if backend.lastLogLevel != "warn" || backend.lastLogMsg != "检查更新失败" {
		t.Fatalf("log forwarded = %q %q", backend.lastLogLevel, backend.lastLogMsg)
	}
	if backend.restarts != 1 || backend.quits != 1 {
		t.Fatalf("restart/quit = %d/%d", backend.restarts, backend.quits)
	}
}

func TestServerRejectsBadTokenAndInvalidRequests(t *testing.T) {
	backend := &fakeBackend{state: State{Config: *config.Default()}}
	_, client := startTestServer(t, backend)
	ctx := testContext(t)

	bad := *client
	bad.token = "wrong-token-value-that-is-long-enough"
	if _, err := bad.State(ctx); err == nil {
		t.Fatal("wrong token was accepted")
	}

	if _, err := client.Logs(ctx, 0); err != nil {
		t.Fatalf("logs: %v", err)
	}
	req, err := newAuthedRequest(ctx, client, "GET", "/v1/logs?after=abc", nil)
	if err != nil {
		t.Fatalf("build invalid after request: %v", err)
	}
	resp, err := client.http.Do(req)
	if err != nil {
		t.Fatalf("invalid after request: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Fatalf("invalid after status = %d, want 400", resp.StatusCode)
	}

	req, _ = newAuthedRequest(ctx, client, "POST", "/v1/log", []byte(`{"level":"info","message":""}`))
	resp, err = client.http.Do(req)
	if err != nil {
		t.Fatalf("empty log request: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Fatalf("empty log status = %d, want 400", resp.StatusCode)
	}
}

func TestServerReportsBackendErrors(t *testing.T) {
	backend := &fakeBackend{
		state:        State{Config: *config.Default()},
		autoStartErr: errors.New("创建自启动任务失败"),
		rebuildErr:   errors.New("清理失败"),
		bridgeErr:    errors.New("注册浏览器原生消息宿主失败"),
	}
	_, client := startTestServer(t, backend)
	ctx := testContext(t)

	if _, err := client.SetAutoStart(ctx, true); err == nil {
		t.Fatal("autostart error not reported")
	}
	if err := client.Rebuild(ctx); err == nil {
		t.Fatal("rebuild error not reported")
	}
	if err := client.RegisterBridge(ctx); err == nil {
		t.Fatal("bridge error not reported")
	}
	if err := client.RemoveBridge(ctx); err == nil {
		t.Fatal("remove bridge error not reported")
	}
}

func TestDiscoveryRoundTripAndRemoveIfPID(t *testing.T) {
	isolateTemp(t)
	info := Info{Port: 5000, Token: "local-control-token-for-tests", PID: os.Getpid()}
	if err := WriteInfo(info); err != nil {
		t.Fatalf("WriteInfo: %v", err)
	}
	got, err := ReadInfo()
	if err != nil {
		t.Fatalf("ReadInfo: %v", err)
	}
	if got != info {
		t.Fatalf("ReadInfo = %+v, want %+v", got, info)
	}

	RemoveInfoIfPID(info.PID + 1)
	if _, err := ReadInfo(); err != nil {
		t.Fatalf("wrong pid removed discovery file: %v", err)
	}
	RemoveInfoIfPID(info.PID)
	if _, err := ReadInfo(); err == nil {
		t.Fatal("discovery file not removed for matching pid")
	}
	if err := WriteInfo(Info{Port: 0}); err == nil {
		t.Fatal("invalid discovery info accepted")
	}
}

func TestRemoteDoesNotRetryBusinessErrors(t *testing.T) {
	isolateTemp(t)
	backend := &fakeBackend{
		state:        State{Config: *config.Default()},
		autoStartErr: errors.New("创建自启动任务失败"),
	}
	srv, err := NewServer(backend)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	srv.Start()
	t.Cleanup(srv.Shutdown)
	if err := WriteInfo(srv.Info(os.Getpid())); err != nil {
		t.Fatalf("WriteInfo: %v", err)
	}

	remote := NewRemote()
	ctx := testContext(t)
	if _, err := remote.SetAutoStart(ctx, true); err == nil {
		t.Fatal("business error not returned")
	}
	backend.mu.Lock()
	calls := backend.autoStartCalls
	backend.mu.Unlock()
	if calls != 1 {
		t.Fatalf("autostart calls = %d, want 1 (no retry after business error)", calls)
	}
}

func TestRemoteReconnectsAfterCoreRestart(t *testing.T) {
	isolateTemp(t)
	first := &fakeBackend{state: State{Config: *config.Default(), AutoStart: true}}
	srv1, err := NewServer(first)
	if err != nil {
		t.Fatalf("new first server: %v", err)
	}
	srv1.Start()
	info := srv1.Info(os.Getpid())
	if err := WriteInfo(info); err != nil {
		t.Fatalf("WriteInfo: %v", err)
	}

	remote := NewRemote()
	ctx := testContext(t)
	st, err := remote.State(ctx)
	if err != nil {
		t.Fatalf("initial state: %v", err)
	}
	if !st.AutoStart {
		t.Fatalf("initial state = %+v", st)
	}

	srv1.Shutdown()
	second := &fakeBackend{state: State{Config: *config.Default(), AutoStart: false}}
	srv2, err := NewServer(second)
	if err != nil {
		t.Fatalf("new second server: %v", err)
	}
	srv2.Start()
	t.Cleanup(srv2.Shutdown)
	if err := WriteInfo(srv2.Info(os.Getpid())); err != nil {
		t.Fatalf("WriteInfo second: %v", err)
	}

	st, err = remote.State(ctx)
	if err != nil {
		t.Fatalf("state after restart: %v", err)
	}
	if st.AutoStart {
		t.Fatalf("state did not come from new core: %+v", st)
	}
}

func TestRemoteConcurrentRequestsDoNotSerialize(t *testing.T) {
	isolateTemp(t)
	gate := make(chan struct{})
	entered := make(chan struct{}, 1)
	backend := &fakeBackend{
		state:        State{Config: *config.Default()},
		logs:         Logs{Entries: []logbuf.Entry{{Level: "info", Msg: "hello", Seq: 1}}, LastSeq: 1},
		stateGate:    gate,
		stateEntered: entered,
	}
	srv, err := NewServer(backend)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	srv.Start()
	t.Cleanup(srv.Shutdown)
	if err := WriteInfo(srv.Info(os.Getpid())); err != nil {
		t.Fatalf("WriteInfo: %v", err)
	}

	remote := NewRemote()
	stateDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := remote.State(ctx)
		stateDone <- err
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("state request did not reach the backend")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := remote.Logs(ctx, 0); err != nil {
		t.Fatalf("logs blocked by in-flight state request: %v", err)
	}
	close(gate)
	if err := <-stateDone; err != nil {
		t.Fatalf("state: %v", err)
	}
}

func TestRemoteTimeoutIsNotConnectionErrorAndRebuildNotRetried(t *testing.T) {
	isolateTemp(t)
	gate := make(chan struct{})
	entered := make(chan struct{}, 1)
	backend := &fakeBackend{
		state:          State{Config: *config.Default()},
		rebuildGate:    gate,
		rebuildEntered: entered,
	}
	srv, err := NewServer(backend)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	srv.Start()
	t.Cleanup(srv.Shutdown)
	if err := WriteInfo(srv.Info(os.Getpid())); err != nil {
		t.Fatalf("WriteInfo: %v", err)
	}
	defer close(gate)

	remote := NewRemote()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err = remote.Rebuild(ctx)
	if err == nil {
		t.Fatal("timed out rebuild reported success")
	}
	if IsConnectionError(err) {
		t.Fatalf("timeout classified as connection error: %v", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error does not wrap deadline exceeded: %v", err)
	}
	select {
	case <-entered:
	default:
		t.Fatal("rebuild request did not reach the backend")
	}
	backend.mu.Lock()
	rebuilds := backend.rebuilds
	backend.mu.Unlock()
	if rebuilds != 1 {
		t.Fatalf("rebuild calls = %d, want 1 after timeout", rebuilds)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestRemoteRetriesConnectionErrorOnce(t *testing.T) {
	isolateTemp(t)
	if err := WriteInfo(Info{Port: 1, Token: strings.Repeat("a", 32), PID: os.Getpid()}); err != nil {
		t.Fatalf("WriteInfo: %v", err)
	}
	body, err := json.Marshal(State{Config: *config.Default(), AutoStart: true})
	if err != nil {
		t.Fatalf("marshal state: %v", err)
	}
	var calls int32
	client := &Client{
		base:  "http://127.0.0.1:1",
		token: strings.Repeat("a", 32),
		http: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			if atomic.AddInt32(&calls, 1) == 1 {
				return nil, errors.New("dial failed")
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(bytes.NewReader(body)),
			}, nil
		})},
	}
	remote := NewRemote()
	remote.newClient = func(Info) *Client { return client }

	st, err := remote.State(testContext(t))
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if !st.AutoStart || atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("state = %+v, calls = %d, want retry exactly once", st, calls)
	}
}

func TestRemoteMissingDiscoveryIsConnectionError(t *testing.T) {
	isolateTemp(t)
	_, err := NewRemote().State(testContext(t))
	if err == nil {
		t.Fatal("missing discovery file reported success")
	}
	if !IsConnectionError(err) || !errors.Is(err, ErrConnection) {
		t.Fatalf("missing discovery error not classified as connection failure: %v", err)
	}
}
