package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestFinishCoreWaitsBeforeCleanupAndExitLog(t *testing.T) {
	var events []string
	finishCore(
		func() { events = append(events, "cancel") },
		func() { events = append(events, "wait") },
		false,
		nil,
		func() error {
			events = append(events, "clear")
			return errors.New("清理失败")
		},
		func(format string, args ...any) {
			events = append(events, fmt.Sprintf(format, args...))
		},
		func(format string, args ...any) {
			events = append(events, "warn:"+fmt.Sprintf(format, args...))
		},
	)
	if len(events) < 5 {
		t.Fatalf("events = %v", events)
	}
	if events[0] != "cancel" {
		t.Fatalf("first event = %q, want cancel", events[0])
	}
	if !strings.Contains(events[1], "开始退出") {
		t.Fatalf("second event = %q, want start log", events[1])
	}
	if events[2] != "wait" || events[3] != "clear" {
		t.Fatalf("cleanup order = %v", events)
	}
	if !strings.Contains(events[len(events)-1], "已退出") {
		t.Fatalf("last event = %q, want exit log", events[len(events)-1])
	}
	foundWarn := false
	for _, event := range events {
		if strings.HasPrefix(event, "warn:") {
			foundWarn = true
		}
	}
	if !foundWarn {
		t.Fatalf("cleanup failure not reported: %v", events)
	}
}

func TestFinishCoreRestartSkipsCleanup(t *testing.T) {
	var events []string
	finishCore(
		func() { events = append(events, "cancel") },
		func() { events = append(events, "wait") },
		true,
		func() { events = append(events, "launch") },
		func() error {
			events = append(events, "clear")
			return nil
		},
		func(format string, args ...any) { events = append(events, "info") },
		func(format string, args ...any) { events = append(events, "warn") },
	)
	joined := strings.Join(events, ",")
	if !strings.Contains(joined, "wait,launch") {
		t.Fatalf("restart order = %v", events)
	}
	if strings.Contains(joined, "clear") {
		t.Fatalf("restart cleared output: %v", events)
	}
}

func TestWithOutputLockSerializesWriters(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan struct{})
	go func() {
		withOutputLock(func() {
			close(entered)
			<-release
		})
		close(firstDone)
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("first writer did not enter the lock")
	}

	secondEntered := make(chan struct{})
	secondDone := make(chan struct{})
	go func() {
		withOutputLock(func() { close(secondEntered) })
		close(secondDone)
	}()
	select {
	case <-secondEntered:
		t.Fatal("second writer entered the lock while the first held it")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	select {
	case <-firstDone:
	case <-time.After(time.Second):
		t.Fatal("first writer did not finish")
	}
	select {
	case <-secondDone:
	case <-time.After(time.Second):
		t.Fatal("second writer did not finish after release")
	}
}
