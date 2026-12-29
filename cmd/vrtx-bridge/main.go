package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const activationTimeout = 4 * time.Second

type brokerResult struct {
	message tabCommandResultMessage
	ok      bool
}

type tabCommandBroker struct {
	codec   *nativeCodec
	mu      sync.Mutex
	pending map[string]chan brokerResult
}

func newTabCommandBroker(codec *nativeCodec) *tabCommandBroker {
	return &tabCommandBroker{
		codec:   codec,
		pending: make(map[string]chan brokerResult),
	}
}

func randomRequestID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}

func (b *tabCommandBroker) Send(ctx context.Context, command string, tabID int64) error {
	if !validTabCommand(command) {
		return errors.New("标签页操作无效")
	}
	if !validTabID(tabID) {
		return errors.New("标签页编号无效")
	}
	requestID, err := randomRequestID()
	if err != nil {
		return errors.New("无法生成请求编号")
	}
	resultCh := make(chan brokerResult, 1)
	b.mu.Lock()
	b.pending[requestID] = resultCh
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.pending, requestID)
		b.mu.Unlock()
	}()

	if err := b.codec.Write(tabCommandMessage{
		Type:      command,
		RequestID: requestID,
		TabID:     tabID,
	}); err != nil {
		return errors.New("扩展连接不可用")
	}

	timer := time.NewTimer(activationTimeout)
	defer timer.Stop()
	select {
	case result := <-resultCh:
		if !result.ok {
			return errors.New("请求已结束")
		}
		if !result.message.OK {
			return errors.New(sanitizePipeError(result.message.Error))
		}
		return nil
	case <-ctx.Done():
		return errors.New("连接已关闭")
	case <-timer.C:
		return errors.New("等待扩展响应超时")
	}
}

func sanitizePipeError(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "激活标签页失败"
	}
	value = strings.Join(strings.Fields(value), " ")
	if len(value) > 512 {
		value = value[:512]
	}
	return value
}

func (b *tabCommandBroker) Complete(message tabCommandResultMessage) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ch, ok := b.pending[message.RequestID]
	if !ok {
		return
	}
	delete(b.pending, message.RequestID)
	ch <- brokerResult{message: message, ok: true}
}

func (b *tabCommandBroker) CancelAll() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for requestID, ch := range b.pending {
		delete(b.pending, requestID)
		ch <- brokerResult{}
	}
}

type readPacket struct {
	body []byte
	err  error
}

func isNativeHostLaunch(args []string) bool {
	allowed := strings.TrimSuffix(nativeHostAllowedOrigin, "/")
	for _, arg := range args {
		if strings.TrimSuffix(arg, "/") == allowed {
			return true
		}
	}
	return false
}

func reportNativeHostError(err error) {
	if err == nil {
		return
	}
	writeNativeHostError(newNativeCodec(os.Stdin, os.Stdout), err.Error())
}

func writeNativeHostError(codec *nativeCodec, message string) {
	if codec == nil || message == "" {
		return
	}
	_ = codec.Write(struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}{Type: "error", Message: message})
}

func main() {
	setupBridgeLog()
	log.Printf("桥接程序启动，PID %d，参数 %d 个", os.Getpid(), len(os.Args)-1)
	code := runBridgeProcess(os.Args[1:])
	log.Printf("桥接程序退出，状态码 %d", code)
	if code != 0 {
		os.Exit(code)
	}
}

func runBridgeProcess(args []string) int {
	nativeLaunch := isNativeHostLaunch(args)
	if len(args) > 0 && !nativeLaunch {
		switch args[0] {
		case "activate", "close":
			if len(args) != 3 {
				log.Print("用法: vrtx-bridge activate|close <instance-id> <tab-id>")
				return 2
			}
			tabID, err := strconv.ParseInt(args[2], 10, 64)
			if err != nil || !validTabID(tabID) || !validInstanceID(args[1]) {
				log.Print("标签页操作参数无效")
				return 2
			}
			if err := runTabCommand(args[1], args[0], tabID); err != nil {
				log.Printf("操作浏览器标签页失败: %v", err)
				return 1
			}
		case "register":
			if len(args) != 1 {
				log.Print("用法: vrtx-bridge register")
				return 2
			}
			if err := registerNativeHost(); err != nil {
				log.Printf("注册浏览器 Native Messaging Host 失败: %v", err)
				return 1
			}
		case "unregister":
			if len(args) != 1 {
				log.Print("用法: vrtx-bridge unregister")
				return 2
			}
			if err := unregisterNativeHost(); err != nil {
				log.Printf("注销浏览器 Native Messaging Host 失败: %v", err)
				return 1
			}
		case "cleanup", "prepare-update":
			if len(args) != 1 {
				log.Print("用法: vrtx-bridge cleanup")
				return 2
			}
			if err := cleanupNativeHost(); err != nil {
				log.Printf("清理桥接程序失败: %v", err)
				return 1
			}
		default:
			log.Printf("未知子命令: %s", args[0])
			return 2
		}
		return 0
	}
	if err := runNativeHost(); err != nil {
		if nativeLaunch {
			reportNativeHostError(err)
		}
		log.Printf("桥接程序退出: %v", err)
		return 1
	}
	return 0
}

func runNativeHost() error {
	codec := newNativeCodec(os.Stdin, os.Stdout)
	packets := make(chan readPacket)
	go func() {
		for {
			body, err := codec.Read()
			packets <- readPacket{body: body, err: err}
			if err != nil {
				return
			}
		}
	}()

	var first readPacket
	select {
	case first = <-packets:
	case <-time.After(10 * time.Second):
		return errors.New("等待扩展握手超时")
	}
	if first.err != nil {
		return fmt.Errorf("读取握手消息: %w", first.err)
	}
	messageType, err := classifyMessage(first.body)
	if err != nil || messageType != "hello" {
		return errors.New("首条消息不是 hello")
	}
	var hello helloMessage
	if err := decodeJSON(first.body, &hello); err != nil {
		return err
	}
	if hello.Version != protocolVersion || !validInstanceID(hello.InstanceID) {
		return errors.New("协议版本或实例编号无效")
	}

	root, err := snapshotRoot()
	if err != nil {
		return err
	}
	store := newSessionStore(root, hello.InstanceID)
	if err := store.Reset(); err != nil {
		return err
	}
	defer store.Cleanup()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	broker := newTabCommandBroker(codec)
	defer broker.CancelAll()

	pipeErrors := make(chan error, 1)
	go func() {
		err := serveNamedPipe(ctx, hello.InstanceID, func(request pipeRequest) pipeResponse {
			if request.Type == "shutdown" {
				cancel()
				return pipeResponse{OK: true}
			}
			if !store.HasTab(request.TabID) {
				return pipeResponse{OK: false, Error: "标签页已不存在"}
			}
			if err := broker.Send(ctx, request.Type, request.TabID); err != nil {
				return pipeResponse{OK: false, Error: err.Error()}
			}
			return pipeResponse{OK: true}
		})
		pipeErrors <- err
	}()

	for {
		var packet readPacket
		select {
		case err := <-pipeErrors:
			if ctx.Err() == nil {
				return fmt.Errorf("激活管道不可用: %w", err)
			}
			return nil
		case packet = <-packets:
		}
		if packet.err != nil {
			if errors.Is(packet.err, io.EOF) || errors.Is(packet.err, io.ErrUnexpectedEOF) {
				return nil
			}
			return packet.err
		}
		messageType, err := classifyMessage(packet.body)
		if err != nil {
			log.Printf("忽略无效消息: %v", err)
			continue
		}
		switch messageType {
		case "snapshot":
			var message snapshotMessage
			if err := decodeJSON(packet.body, &message); err != nil {
				log.Printf("忽略无效快照: %v", err)
				continue
			}
			if err := store.WriteSnapshot(message.Tabs); err != nil {
				log.Printf("写入快照失败: %v", err)
			}
		case "icon":
			var message iconMessage
			if err := decodeJSON(packet.body, &message); err != nil {
				log.Printf("忽略无效图标: %v", err)
				continue
			}
			data, err := base64.StdEncoding.DecodeString(message.Data)
			if err == nil {
				err = store.WriteIcon(message.Key, data)
			}
			if err != nil {
				safeKey := sanitizeTSVField(message.Key)
				log.Printf("忽略图标 %s: %v", safeKey, err)
				writeNativeHostError(codec, fmt.Sprintf("写入网页图标 %s 失败: %v", safeKey, err))
			}
		case "activateResult", "tabResult":
			var message tabCommandResultMessage
			if err := decodeJSON(packet.body, &message); err != nil || message.RequestID == "" {
				log.Print("忽略无效标签页操作结果")
				continue
			}
			broker.Complete(message)
		case "hello":
			log.Print("忽略重复握手消息")
		default:
			log.Printf("忽略未知消息类型 %q", messageType)
		}
	}
}
