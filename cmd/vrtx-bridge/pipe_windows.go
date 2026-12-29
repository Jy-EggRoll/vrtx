//go:build windows

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"vrtx/internal/apppaths"
)

const (
	pipeReadTimeout      = 2 * time.Second
	pipeWriteTimeout     = 2 * time.Second
	pipeClientOpenWindow = 2 * time.Second
	pipeClientReadWait   = 5 * time.Second
)

func pipeName(instanceID string) string {
	return `\\.\pipe\` + apppaths.BridgePipeNamePrefix + instanceID
}

func currentUserPipeAttributes() (*windows.SecurityAttributes, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	sddl := "D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;" + user.User.Sid.String() + ")"
	descriptor, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil, err
	}
	return &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: descriptor,
	}, nil
}

func serveNamedPipe(ctx context.Context, instanceID string, handler func(pipeRequest) pipeResponse) error {
	attributes, err := currentUserPipeAttributes()
	if err != nil {
		return err
	}
	name := pipeName(instanceID)
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		handle, err := windows.CreateNamedPipe(
			namePtr,
			windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
			0,
			1,
			maxPipeMessageBytes,
			maxPipeMessageBytes,
			0,
			attributes,
		)
		if err != nil {
			return err
		}
		if err := connectNamedPipe(ctx, handle); err != nil {
			if errors.Is(err, context.Canceled) {
				return err
			}
			_ = windows.CloseHandle(handle)
			return err
		}
		file := os.NewFile(uintptr(handle), name)
		servePipeClient(file, handler)
		_ = file.Close()
	}
}

func connectNamedPipe(ctx context.Context, handle windows.Handle) error {
	done := make(chan error, 1)
	go func() {
		err := windows.ConnectNamedPipe(handle, nil)
		if errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
			err = nil
		}
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		_ = windows.CloseHandle(handle)
		return ctx.Err()
	}
}

func servePipeClient(file *os.File, handler func(pipeRequest) pipeResponse) {
	line, err := readPipeLine(file, maxPipeMessageBytes, pipeReadTimeout)
	if err != nil {
		return
	}
	var request pipeRequest
	if json.Unmarshal(bytes.TrimSpace(line), &request) != nil {
		_ = writePipeJSON(file, pipeResponse{OK: false, Error: "请求无效"}, pipeWriteTimeout)
		return
	}
	if validTabCommand(request.Type) {
		if !validTabID(request.TabID) {
			_ = writePipeJSON(file, pipeResponse{OK: false, Error: "请求无效"}, pipeWriteTimeout)
			return
		}
	} else if request.Type != "shutdown" {
		_ = writePipeJSON(file, pipeResponse{OK: false, Error: "请求无效"}, pipeWriteTimeout)
		return
	}
	response := handler(request)
	_ = writePipeJSON(file, response, pipeWriteTimeout)
}

func runTabCommand(instanceID, command string, tabID int64) error {
	if !validTabCommand(command) {
		return errors.New("标签页操作无效")
	}
	return runPipeRequest(instanceID, pipeRequest{Type: command, TabID: tabID}, pipeClientReadWait)
}

func runShutdownCommand(instanceID string) error {
	handle, err := openPipeClient(instanceID)
	if err != nil {
		return err
	}

	var serverPID uint32
	if err := windows.GetNamedPipeServerProcessId(handle, &serverPID); err != nil {
		_ = windows.CloseHandle(handle)
		return fmt.Errorf("读取桥接进程编号: %w", err)
	}
	var process windows.Handle
	if serverPID != 0 {
		process, _ = windows.OpenProcess(windows.SYNCHRONIZE, false, serverPID)
	}

	file := os.NewFile(uintptr(handle), pipeName(instanceID))
	err = runPipeRequestOnFile(file, pipeRequest{Type: "shutdown"}, pipeClientReadWait)
	_ = file.Close()
	if err != nil {
		if process != 0 {
			_ = windows.CloseHandle(process)
		}
		return err
	}
	if process == 0 {
		return nil
	}
	defer windows.CloseHandle(process)
	event, err := windows.WaitForSingleObject(process, 5000)
	if err != nil {
		return fmt.Errorf("等待桥接进程退出: %w", err)
	}
	if event != windows.WAIT_OBJECT_0 {
		return errors.New("等待桥接进程退出超时")
	}
	return nil
}

func runPipeRequest(instanceID string, request pipeRequest, readWait time.Duration) error {
	handle, err := openPipeClient(instanceID)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(handle), pipeName(instanceID))
	defer file.Close()
	return runPipeRequestOnFile(file, request, readWait)
}

func openPipeClient(instanceID string) (windows.Handle, error) {
	name := pipeName(instanceID)
	deadline := time.Now().Add(pipeClientOpenWindow)
	var handle windows.Handle
	for {
		namePtr, err := windows.UTF16PtrFromString(name)
		if err != nil {
			return 0, err
		}
		handle, err = windows.CreateFile(
			namePtr,
			windows.GENERIC_READ|windows.GENERIC_WRITE,
			0,
			nil,
			windows.OPEN_EXISTING,
			0,
			0,
		)
		if err == nil {
			return handle, nil
		}
		if (!errors.Is(err, windows.ERROR_PIPE_BUSY) && !errors.Is(err, windows.ERROR_FILE_NOT_FOUND)) ||
			time.Now().After(deadline) {
			return 0, fmt.Errorf("打开命名管道: %w", err)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func runPipeRequestOnFile(file *os.File, request pipeRequest, readWait time.Duration) error {
	if err := writePipeJSON(file, request, pipeWriteTimeout); err != nil {
		return err
	}
	line, err := readPipeLine(file, maxPipeMessageBytes, readWait)
	if err != nil {
		return err
	}
	var response pipeResponse
	if err := json.Unmarshal(bytes.TrimSpace(line), &response); err != nil {
		return err
	}
	if !response.OK {
		return errors.New(response.Error)
	}
	return nil
}

func stopBridgeInstances(root string) error {
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !validInstanceID(entry.Name()) {
			continue
		}
		if err := runShutdownCommand(entry.Name()); err != nil && !bridgeInstanceGone(err) {
			return fmt.Errorf("停止桥接实例 %s: %w", entry.Name(), err)
		}
	}
	return nil
}

func bridgeInstanceGone(err error) bool {
	return errors.Is(err, windows.ERROR_FILE_NOT_FOUND) ||
		errors.Is(err, windows.ERROR_BROKEN_PIPE) ||
		errors.Is(err, windows.ERROR_NO_DATA) ||
		errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED)
}

func writePipeJSON(file *os.File, value any, timeout time.Duration) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	done := make(chan error, 1)
	go func() {
		_, err := file.Write(data)
		done <- err
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		_ = file.Close()
		return errors.New("管道写入超时")
	}
}

func readPipeLine(file *os.File, limit int, timeout time.Duration) ([]byte, error) {
	done := make(chan readPacket, 1)
	go func() {
		reader := bufio.NewReader(io.LimitReader(file, int64(limit)+1))
		line, err := reader.ReadBytes('\n')
		if err == nil && len(line) > limit {
			err = errors.New("管道消息过大")
		}
		done <- readPacket{body: line, err: err}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case result := <-done:
		return result.body, result.err
	case <-timer.C:
		_ = file.Close()
		return nil, errors.New("等待管道数据超时")
	}
}
