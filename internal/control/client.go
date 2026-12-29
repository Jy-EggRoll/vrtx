package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"vrtx/internal/config"
)

// ErrConnection 标记请求没有送达核心，可以重新发现后重试。
var ErrConnection = errors.New("连接核心进程失败")

// connectionError 表示请求没有送达核心，可以重新发现后重试。
type connectionError struct{ err error }

func (e *connectionError) Error() string { return e.err.Error() }
func (e *connectionError) Unwrap() error { return e.err }
func (e *connectionError) Is(target error) bool {
	return target == ErrConnection
}

// IsConnectionError 报告错误是否属于连接失败。超时、取消与核心返回的业务
// 错误都不算连接失败：请求可能已经执行，重试会造成重复副作用。
func IsConnectionError(err error) bool {
	var target *connectionError
	return errors.As(err, &target) || errors.Is(err, ErrConnection)
}

// statusError 是核心返回的非成功状态；请求已经执行，不能重试。
type statusError struct {
	status  int
	message string
}

func (e *statusError) Error() string {
	if e.message != "" {
		return "核心进程：" + e.message
	}
	return fmt.Sprintf("核心进程返回状态 %d", e.status)
}

// Client 访问核心控制接口。零值不可用，请用 NewClient 创建。
type Client struct {
	base  string
	token string
	http  *http.Client
}

// NewClient 根据发现信息创建客户端。客户端不设固定超时，所有请求都使用
// 调用方传入的 ctx 决定等待多久。
func NewClient(info Info) *Client {
	return &Client{
		base:  fmt.Sprintf("http://127.0.0.1:%d", info.Port),
		token: info.Token,
		http:  &http.Client{},
	}
}

// State 查询核心状态与生效配置。
func (c *Client) State(ctx context.Context) (State, error) {
	var out State
	err := c.do(ctx, http.MethodGet, "/v1/state", nil, &out)
	return out, err
}

// Logs 拉取日志。after 为 0 时返回完整快照，否则只返回该序号之后的增量。
func (c *Client) Logs(ctx context.Context, after uint64) (Logs, error) {
	path := "/v1/logs"
	if after > 0 {
		path += fmt.Sprintf("?after=%d", after)
	}
	var out Logs
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// ApplyConfig 让核心保存并应用配置。
func (c *Client) ApplyConfig(ctx context.Context, cfg config.Config) (ApplyResult, error) {
	var out ApplyResult
	err := c.do(ctx, http.MethodPost, "/v1/config", cfg, &out)
	return out, err
}

// SetAutoStart 切换开机自动启动。
func (c *Client) SetAutoStart(ctx context.Context, on bool) (State, error) {
	var out State
	err := c.do(ctx, http.MethodPost, "/v1/autostart", map[string]bool{"on": on}, &out)
	return out, err
}

// Rebuild 让核心清理并重建搜索结果。
func (c *Client) Rebuild(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/v1/rebuild", nil, nil)
}

// RegisterBridge 让核心重新注册浏览器桥接。
func (c *Client) RegisterBridge(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/v1/bridge/register", nil, nil)
}

// RemoveBridge 让核心移除浏览器桥接注册。
func (c *Client) RemoveBridge(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/v1/bridge/remove", nil, nil)
}

// Log 请核心把一条日志写入它的日志体系。
func (c *Client) Log(ctx context.Context, level, message string) error {
	return c.do(ctx, http.MethodPost, "/v1/log", LogRequest{Level: level, Message: message}, nil)
}

// Restart 请求核心重启。
func (c *Client) Restart(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/v1/restart", nil, nil)
}

// Quit 请求核心退出。
func (c *Client) Quit(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/v1/quit", nil, nil)
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("编码请求：%w", err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return fmt.Errorf("构建请求：%w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("核心请求未完成：%w", ctxErr)
		}
		return &connectionError{err: fmt.Errorf("连接核心进程：%w", err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		var failure ErrorResponse
		if json.Unmarshal(data, &failure) == nil && failure.Error != "" {
			return &statusError{status: resp.StatusCode, message: failure.Error}
		}
		return &statusError{status: resp.StatusCode}
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("解析响应：%w", err)
	}
	return nil
}
