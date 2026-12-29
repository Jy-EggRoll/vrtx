package control

import (
	"context"
	"fmt"
	"sync"

	"vrtx/internal/config"
)

// Remote 是会自动重新发现核心的客户端。核心重启后端口与令牌都会变化，
// 每次请求都重新读取发现文件，只有发现信息变化时才更换底层客户端。
type Remote struct {
	mu        sync.Mutex
	info      Info
	client    *Client
	newClient func(Info) *Client
}

// NewRemote 创建一个尚未连接的客户端。
func NewRemote() *Remote { return &Remote{newClient: NewClient} }

// clientForRequest 读取当前发现文件并返回对应客户端。锁只保护发现信息的
// 比较与缓存，不覆盖 HTTP 请求，因此并发请求可以同时进行。
func (r *Remote) clientForRequest() (*Client, error) {
	info, err := ReadInfo()
	if err != nil {
		return nil, &connectionError{err: fmt.Errorf("读取核心发现文件：%w", err)}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.client != nil && r.info == info {
		return r.client, nil
	}
	factory := r.newClient
	if factory == nil {
		factory = NewClient
	}
	r.client = factory(info)
	r.info = info
	return r.client, nil
}

func (r *Remote) with(ctx context.Context, retry bool, fn func(*Client) error) error {
	client, err := r.clientForRequest()
	if err != nil {
		return err
	}
	err = fn(client)
	if err == nil || !retry || !IsConnectionError(err) {
		return err
	}
	// 连接失败后重新读取发现文件重试一次；核心拒绝或超时都不能重试。
	client, refreshErr := r.clientForRequest()
	if refreshErr != nil {
		return err
	}
	return fn(client)
}

// State 查询核心状态。
func (r *Remote) State(ctx context.Context) (State, error) {
	var out State
	err := r.with(ctx, true, func(c *Client) error {
		var err error
		out, err = c.State(ctx)
		return err
	})
	return out, err
}

// Logs 拉取日志快照或增量。
func (r *Remote) Logs(ctx context.Context, after uint64) (Logs, error) {
	var out Logs
	err := r.with(ctx, true, func(c *Client) error {
		var err error
		out, err = c.Logs(ctx, after)
		return err
	})
	return out, err
}

// ApplyConfig 让核心保存并应用配置。
func (r *Remote) ApplyConfig(ctx context.Context, cfg config.Config) (ApplyResult, error) {
	var out ApplyResult
	err := r.with(ctx, true, func(c *Client) error {
		var err error
		out, err = c.ApplyConfig(ctx, cfg)
		return err
	})
	return out, err
}

// SetAutoStart 切换开机自动启动。
func (r *Remote) SetAutoStart(ctx context.Context, on bool) (State, error) {
	var out State
	err := r.with(ctx, true, func(c *Client) error {
		var err error
		out, err = c.SetAutoStart(ctx, on)
		return err
	})
	return out, err
}

// Rebuild 让核心清理并重建搜索结果。重建耗时较长且不可重复执行，
// 连接失败时不自动重试，由调用方决定是否再次发起。
func (r *Remote) Rebuild(ctx context.Context) error {
	return r.with(ctx, false, func(c *Client) error { return c.Rebuild(ctx) })
}

// RegisterBridge 让核心重新注册浏览器桥接。
func (r *Remote) RegisterBridge(ctx context.Context) error {
	return r.with(ctx, true, func(c *Client) error { return c.RegisterBridge(ctx) })
}

// RemoveBridge 让核心移除浏览器桥接注册。
func (r *Remote) RemoveBridge(ctx context.Context) error {
	return r.with(ctx, true, func(c *Client) error { return c.RemoveBridge(ctx) })
}

// Log 请核心把一条日志写入它的日志体系。
func (r *Remote) Log(ctx context.Context, level, message string) error {
	return r.with(ctx, true, func(c *Client) error { return c.Log(ctx, level, message) })
}

// Quit 请求核心退出。
func (r *Remote) Quit(ctx context.Context) error {
	return r.with(ctx, true, func(c *Client) error { return c.Quit(ctx) })
}
