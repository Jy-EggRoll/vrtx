package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSnapshotRootUsesTemporaryDirectory(t *testing.T) {
	root, err := snapshotRoot()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(os.TempDir(), "dev.eggroll.vrtx", "browser-tabs")
	if root != want {
		t.Fatalf("快照目录应为 %q，实际 %q", want, root)
	}
}

func TestWriteSnapshotSanitizesFields(t *testing.T) {
	store := newSessionStore(t.TempDir(), "123e4567-e89b-42d3-a456-426614174000")
	if err := store.Reset(); err != nil {
		t.Fatal(err)
	}
	err := store.WriteSnapshot([]browserTab{{
		ID:       7,
		WindowID: 9,
		Title:    "标题\t带\n换行\r",
		URL:      "https://example.com/a",
	}})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(store.snapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 {
		t.Fatalf("应只有一行: %q", data)
	}
	fields := strings.Split(lines[0], "\t")
	if len(fields) != 6 {
		t.Fatalf("应恰有 6 列: %#v", fields)
	}
	if fields[4] != "标题 带 换行" || strings.ContainsAny(fields[4]+fields[5], "\r\n") {
		t.Fatalf("字段清洗错误: %#v", fields)
	}
	if !store.HasTab(7) || store.HasTab(8) {
		t.Fatal("当前标签页集合不正确")
	}
}

func TestWriteIconRequiresCurrentOriginAndPNG(t *testing.T) {
	store := newSessionStore(t.TempDir(), "123e4567-e89b-42d3-a456-426614174000")
	if err := store.Reset(); err != nil {
		t.Fatal(err)
	}
	origin := "https://example.com"
	png := []byte("\x89PNG\r\n\x1a\n0123456789")
	if err := store.WriteIcon(origin, png); err == nil {
		t.Fatal("快照外来源不应允许写图标")
	}
	if err := store.WriteSnapshot([]browserTab{{ID: 1, WindowID: 1, URL: origin + "/a"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteIcon(origin, []byte("not png")); err == nil {
		t.Fatal("非 PNG 应被拒绝")
	}
	if err := store.WriteIcon(origin, png); err != nil {
		t.Fatal(err)
	}
}

func TestWebOriginNormalizesDefaultPorts(t *testing.T) {
	origin, ok := webOrigin("HTTPS://Example.COM:443/a")
	if !ok || origin != "https://example.com" {
		t.Fatalf("来源未规范化: %q, %v", origin, ok)
	}
	origin, ok = webOrigin("http://[::1]:8080/a")
	if !ok || origin != "http://[::1]:8080" {
		t.Fatalf("IPv6 来源错误: %q, %v", origin, ok)
	}
}

func TestWriteSnapshotEnforcesCentralLimits(t *testing.T) {
	store := newSessionStore(t.TempDir(), "123e4567-e89b-42d3-a456-426614174000")
	if err := store.Reset(); err != nil {
		t.Fatal(err)
	}
	tabs := make([]browserTab, maxSnapshotTabs+10)
	for index := range tabs {
		tabs[index] = browserTab{
			ID:       int64(index),
			WindowID: 1,
			Title:    "标题",
			URL:      fmt.Sprintf("https://example.com/%d", index),
		}
	}
	tabs[0].Title = strings.Repeat("中", maxSnapshotTitleBytes)
	tabs[0].URL = "https://example.com/?q=" + strings.Repeat("a", maxSnapshotURLBytes*2)
	if err := store.WriteSnapshot(tabs); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(store.snapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != maxSnapshotTabs {
		t.Fatalf("快照行数应为 %d，实际 %d", maxSnapshotTabs, len(lines))
	}
	fields := strings.Split(lines[0], "\t")
	if len(fields) != 6 {
		t.Fatalf("首行字段数错误: %#v", fields)
	}
	if len(fields[4]) > maxSnapshotTitleBytes || !utf8.ValidString(fields[4]) {
		t.Fatalf("标题截断错误: %d 字节", len(fields[4]))
	}
	if len(fields[5]) > maxSnapshotURLBytes {
		t.Fatalf("URL 截断错误: %d 字节", len(fields[5]))
	}
	if !store.HasTab(maxSnapshotTabs-1) || store.HasTab(maxSnapshotTabs) {
		t.Fatal("标签页数量上限未生效")
	}
}

func TestWriteSnapshotCountsDuplicateRowsTowardLimit(t *testing.T) {
	store := newSessionStore(t.TempDir(), "123e4567-e89b-42d3-a456-426614174000")
	if err := store.Reset(); err != nil {
		t.Fatal(err)
	}
	tabs := make([]browserTab, maxSnapshotTabs+20)
	for index := range tabs {
		tabs[index] = browserTab{
			ID:       1,
			WindowID: 1,
			Title:    "重复",
			URL:      "https://example.com/",
		}
	}
	if err := store.WriteSnapshot(tabs); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(store.snapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(string(data), "\n"); lines != maxSnapshotTabs {
		t.Fatalf("重复行不应绕过数量上限，实际 %d 行", lines)
	}
}
