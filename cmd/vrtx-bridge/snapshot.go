package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	maxSnapshotTabs       = 4096
	maxSnapshotTitleBytes = 1024
	maxSnapshotURLBytes   = 8192
)

func snapshotRoot() (string, error) {
	if local := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); local != "" {
		return filepath.Join(local, "VRTX", "browser-tabs"), nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "VRTX", "browser-tabs"), nil
}

func webOrigin(value string) (string, bool) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" {
		return "", false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	port := parsed.Port()
	if (parsed.Scheme == "http" && port == "80") || (parsed.Scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		return parsed.Scheme + "://" + net.JoinHostPort(host, port), true
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return parsed.Scheme + "://" + host, true
}

func sanitizeTSVField(value string) string {
	replacer := strings.NewReplacer("\t", " ", "\r", " ", "\n", " ")
	return strings.TrimSpace(replacer.Replace(value))
}

func truncateUTF8Bytes(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	value = value[:limit]
	for len(value) > 0 && !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}

func iconContentName(origin string) string {
	sum := sha256.Sum256([]byte(origin))
	return hex.EncodeToString(sum[:]) + ".png"
}

type sessionStore struct {
	root           string
	instanceID     string
	dir            string
	iconDir        string
	snapshotPath   string
	mu             sync.RWMutex
	allowedTabs    map[int64]struct{}
	allowedOrigins map[string]struct{}
}

func newSessionStore(root, instanceID string) *sessionStore {
	dir := filepath.Join(root, instanceID)
	return &sessionStore{
		root:           root,
		instanceID:     instanceID,
		dir:            dir,
		iconDir:        filepath.Join(dir, "icons"),
		snapshotPath:   filepath.Join(dir, "tabs.tsv"),
		allowedTabs:    make(map[int64]struct{}),
		allowedOrigins: make(map[string]struct{}),
	}
}

func (s *sessionStore) Reset() error {
	if err := os.RemoveAll(s.dir); err != nil {
		return err
	}
	s.mu.Lock()
	s.allowedTabs = make(map[int64]struct{})
	s.allowedOrigins = make(map[string]struct{})
	s.mu.Unlock()
	return os.MkdirAll(s.iconDir, 0700)
}

func (s *sessionStore) Cleanup() {
	_ = os.RemoveAll(s.dir)
}

func (s *sessionStore) WriteSnapshot(tabs []browserTab) error {
	lines := make([]string, 0, len(tabs))
	allowedTabs := make(map[int64]struct{})
	origins := make(map[string]struct{})
	writtenTabs := 0
	for _, tab := range tabs {
		if !validTabID(tab.ID) || tab.WindowID < 0 {
			continue
		}
		origin, ok := webOrigin(tab.URL)
		if !ok {
			continue
		}
		if writtenTabs >= maxSnapshotTabs {
			break
		}
		writtenTabs++
		allowedTabs[tab.ID] = struct{}{}
		origins[origin] = struct{}{}
		title := sanitizeTSVField(truncateUTF8Bytes(tab.Title, maxSnapshotTitleBytes))
		if title == "" {
			title = sanitizeTSVField(truncateUTF8Bytes(tab.URL, maxSnapshotURLBytes))
		}
		iconPath := filepath.Join(s.iconDir, iconContentName(origin))
		lines = append(lines, strings.Join([]string{
			s.instanceID,
			fmt.Sprintf("%d", tab.ID),
			fmt.Sprintf("%d", tab.WindowID),
			iconPath,
			title,
			sanitizeTSVField(truncateUTF8Bytes(tab.URL, maxSnapshotURLBytes)),
		}, "\t"))
	}
	s.mu.Lock()
	s.allowedTabs = allowedTabs
	s.allowedOrigins = origins
	s.mu.Unlock()
	content := ""
	if len(lines) > 0 {
		content = strings.Join(lines, "\n") + "\n"
	}
	return writeFileAtomic(s.snapshotPath, []byte(content))
}

func (s *sessionStore) WriteIcon(origin string, data []byte) error {
	if len(data) == 0 || len(data) > 256*1024 {
		return errors.New("图标大小无效")
	}
	s.mu.RLock()
	_, allowed := s.allowedOrigins[origin]
	s.mu.RUnlock()
	if !allowed {
		return errors.New("图标不属于当前标签页快照")
	}
	if !strings.HasPrefix(string(data), "\x89PNG\r\n\x1a\n") {
		return errors.New("图标不是 PNG")
	}
	return writeFileAtomic(filepath.Join(s.iconDir, iconContentName(origin)), data)
}

func (s *sessionStore) HasTab(tabID int64) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.allowedTabs[tabID]
	return ok
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer os.Remove(name)

	if err := temp.Chmod(0600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return replaceFile(name, path)
}
