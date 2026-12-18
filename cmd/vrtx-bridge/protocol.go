package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sync"
)

const (
	protocolVersion     = 1
	maxNativeIncoming   = 16 << 20
	maxNativeOutgoing   = 1 << 20
	maxPipeMessageBytes = 4096
)

var instanceIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

type nativeCodec struct {
	in     io.Reader
	out    io.Writer
	wmu    sync.Mutex
	maxIn  uint32
	maxOut uint32
}

func newNativeCodec(in io.Reader, out io.Writer) *nativeCodec {
	return &nativeCodec{
		in:     in,
		out:    out,
		maxIn:  maxNativeIncoming,
		maxOut: maxNativeOutgoing,
	}
}

func (c *nativeCodec) Read() ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(c.in, header[:]); err != nil {
		return nil, err
	}
	size := binary.LittleEndian.Uint32(header[:])
	if size == 0 || size > c.maxIn {
		return nil, fmt.Errorf("消息长度无效: %d", size)
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(c.in, body); err != nil {
		return nil, err
	}
	return body, nil
}

func (c *nativeCodec) Write(value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(body) == 0 || uint64(len(body)) > uint64(c.maxOut) {
		return fmt.Errorf("消息过大: %d", len(body))
	}

	c.wmu.Lock()
	defer c.wmu.Unlock()

	var header [4]byte
	binary.LittleEndian.PutUint32(header[:], uint32(len(body)))
	if _, err := c.out.Write(header[:]); err != nil {
		return err
	}
	_, err = c.out.Write(body)
	return err
}

type helloMessage struct {
	Type       string `json:"type"`
	Version    int    `json:"version"`
	InstanceID string `json:"instanceId"`
}

type browserTab struct {
	ID       int64  `json:"id"`
	WindowID int64  `json:"windowId"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	Active   bool   `json:"active"`
	Pinned   bool   `json:"pinned"`
}

type snapshotMessage struct {
	Type string       `json:"type"`
	Tabs []browserTab `json:"tabs"`
}

type iconMessage struct {
	Type string `json:"type"`
	Key  string `json:"key"`
	Data string `json:"data"`
}

type tabCommandMessage struct {
	Type      string `json:"type"`
	RequestID string `json:"requestId"`
	TabID     int64  `json:"tabId"`
}

type tabCommandResultMessage struct {
	Type      string `json:"type"`
	RequestID string `json:"requestId"`
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
}

type pipeRequest struct {
	Type  string `json:"type"`
	TabID int64  `json:"tabId"`
}

type pipeResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

func validInstanceID(value string) bool {
	return instanceIDPattern.MatchString(value)
}

func validTabID(value int64) bool {
	return value >= 0
}

func validTabCommand(value string) bool {
	return value == "activate" || value == "close"
}

func decodeJSON(body []byte, value any) error {
	if err := json.Unmarshal(body, value); err != nil {
		return err
	}
	return nil
}

func classifyMessage(body []byte) (string, error) {
	var envelope struct {
		Type string `json:"type"`
	}
	if err := decodeJSON(body, &envelope); err != nil {
		return "", err
	}
	if envelope.Type == "" {
		return "", errors.New("缺少消息类型")
	}
	return envelope.Type, nil
}
