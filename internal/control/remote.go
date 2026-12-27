package control

import (
	"context"
	"fmt"
	"sync"
	"time"

	"vrtx/internal/config"
)

// Remote 是会自动重新发现核心的客户端。核心重启后端口与令牌都会变化，
// 已打开的设置界面在下一次请求失败时重新读取发现文件继续工作。
type Remote struct {
	mu     sync.Mutex
	client *Client
}

// NewRemote 创建一个尚未连接的客户端。
func NewRemote() *Remote { return &Remote{} }

func (r *Remote) with(fn func(*Client) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.client == nil {
		if err := r.refresh(); err != nil {
			return err
		}
	}
	err := fn(r.client)
	if err == nil {
		return nil
	}
	if !isConnectionError(err) {
		// 核心已执行并返回错误时不能重试，否则会重复执行有副作用的操作。
		return err
	}
	if refreshErr := r.refresh(); refreshErr != nil {
		return err
	}
	return fn(r.client)
}

func (r *Remote) refresh() error {
	info, err := ReadInfo()
	if err != nil {
		return fmt.Errorf("读取核心发现文件：%w", err)
	}
	c := NewClient(info)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := c.State(ctx); err != nil {
		return fmt.Errorf("连接核心进程：%w", err)
	}
	r.client = c
	return nil
}

// State 查询核心状态。
func (r *Remote) State(ctx context.Context) (State, error) {
	var out State
	err := r.with(func(c *Client) error {
		var err error
		out, err = c.State(ctx)
		return err
	})
	return out, err
}

// Logs 拉取日志快照或增量。
func (r *Remote) Logs(ctx context.Context, after uint64) (Logs, error) {
	var out Logs
	err := r.with(func(c *Client) error {
		var err error
		out, err = c.Logs(ctx, after)
		return err
	})
	return out, err
}

// ApplyConfig 让核心保存并应用配置。
func (r *Remote) ApplyConfig(ctx context.Context, cfg config.Config) (ApplyResult, error) {
	var out ApplyResult
	err := r.with(func(c *Client) error {
		var err error
		out, err = c.ApplyConfig(ctx, cfg)
		return err
	})
	return out, err
}

// SetAutoStart 切换开机自动启动。
func (r *Remote) SetAutoStart(ctx context.Context, on bool) (State, error) {
	var out State
	err := r.with(func(c *Client) error {
		var err error
		out, err = c.SetAutoStart(ctx, on)
		return err
	})
	return out, err
}

// Rebuild 让核心清理并重建搜索结果。
func (r *Remote) Rebuild(ctx context.Context) error {
	return r.with(func(c *Client) error { return c.Rebuild(ctx) })
}

// RegisterBridge 让核心重新注册浏览器桥接。
func (r *Remote) RegisterBridge(ctx context.Context) error {
	return r.with(func(c *Client) error { return c.RegisterBridge(ctx) })
}

// RemoveBridge 让核心移除浏览器桥接注册。
func (r *Remote) RemoveBridge(ctx context.Context) error {
	return r.with(func(c *Client) error { return c.RemoveBridge(ctx) })
}

// Log 请核心把一条日志写入它的日志体系。
func (r *Remote) Log(ctx context.Context, level, message string) error {
	return r.with(func(c *Client) error { return c.Log(ctx, level, message) })
}

// Quit 请求核心退出。
func (r *Remote) Quit(ctx context.Context) error {
	return r.with(func(c *Client) error { return c.Quit(ctx) })
}
