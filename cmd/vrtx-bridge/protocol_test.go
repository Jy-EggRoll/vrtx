package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"strings"
	"testing"
)

func TestNativeCodecRoundTrip(t *testing.T) {
	var stream bytes.Buffer
	writer := newNativeCodec(bytes.NewReader(nil), &stream)
	input := tabCommandMessage{Type: "close", RequestID: "abc", TabID: 42}
	if err := writer.Write(input); err != nil {
		t.Fatal(err)
	}
	reader := newNativeCodec(&stream, bytes.NewBuffer(nil))
	body, err := reader.Read()
	if err != nil {
		t.Fatal(err)
	}
	var output tabCommandMessage
	if err := decodeJSON(body, &output); err != nil {
		t.Fatal(err)
	}
	if output != input {
		t.Fatalf("消息不一致: %#v", output)
	}
}

func TestNativeCodecRejectsOversizedMessage(t *testing.T) {
	var stream bytes.Buffer
	_ = binary.Write(&stream, binary.LittleEndian, uint32(maxNativeIncoming+1))
	reader := newNativeCodec(&stream, bytes.NewBuffer(nil))
	if _, err := reader.Read(); err == nil {
		t.Fatal("应拒绝超长消息")
	}
}

func TestInstanceAndTabValidation(t *testing.T) {
	if !validInstanceID("123e4567-e89b-42d3-a456-426614174000") {
		t.Fatal("有效 UUID 被拒绝")
	}
	for _, value := range []string{"", "../x", "123E4567-E89B-42D3-A456-426614174000"} {
		if validInstanceID(value) {
			t.Fatalf("无效实例编号被接受: %q", value)
		}
	}
	if validTabID(-1) || !validTabID(0) {
		t.Fatal("标签页编号校验错误")
	}
	if !validTabCommand("activate") || !validTabCommand("close") || validTabCommand("other") {
		t.Fatal("标签页操作校验错误")
	}
}

func TestActivationBrokerMatchesResult(t *testing.T) {
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	codec := newNativeCodec(bytes.NewReader(nil), writer)
	broker := newTabCommandBroker(codec)
	done := make(chan error, 1)
	go func() {
		done <- broker.Send(context.Background(), "activate", 42)
	}()

	body, err := newNativeCodec(reader, io.Discard).Read()
	if err != nil {
		t.Fatal(err)
	}
	var request tabCommandMessage
	if err := decodeJSON(body, &request); err != nil {
		t.Fatal(err)
	}
	if request.Type != "activate" || request.TabID != 42 || request.RequestID == "" {
		t.Fatalf("激活请求错误: %#v", request)
	}
	broker.Complete(tabCommandResultMessage{
		Type:      "tabResult",
		RequestID: request.RequestID,
		OK:        true,
	})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestNativeHostLaunchArguments(t *testing.T) {
	if !isNativeHostLaunch([]string{nativeHostAllowedOrigin}) {
		t.Fatal("应识别浏览器传入的扩展来源")
	}
	if !isNativeHostLaunch([]string{nativeHostAllowedOrigin, "--parent-window=0"}) {
		t.Fatal("应识别浏览器传入的父窗口参数")
	}
	if !isNativeHostLaunch([]string{"--parent-window=0", strings.TrimSuffix(nativeHostAllowedOrigin, "/")}) {
		t.Fatal("应接受不带尾斜杠且顺序不同的启动参数")
	}
	if isNativeHostLaunch([]string{"chrome-extension://other/"}) {
		t.Fatal("不应接受未授权的扩展来源")
	}
}
