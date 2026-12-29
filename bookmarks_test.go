package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCollectBookmarkInfoBuildsFolderPath(t *testing.T) {
	root := BookmarkNode{Children: []BookmarkNode{
		{
			Type: "folder",
			Name: "工具/收藏",
			Children: []BookmarkNode{{
				Type: "folder",
				Name: "开发",
				Children: []BookmarkNode{{
					Type: "url",
					Name: "Go",
					URL:  "https://go.dev/",
				}},
			}},
		},
		{Type: "url", Name: "顶层", URL: "https://example.com/"},
	}}
	var bookmarks []BookmarkInfo
	collectBookmarkInfo(&root, "", &bookmarks)
	if len(bookmarks) != 2 {
		t.Fatalf("bookmarks = %+v", bookmarks)
	}
	byName := map[string]BookmarkInfo{}
	for _, item := range bookmarks {
		byName[item.Name] = item
	}
	if got := byName["Go"].Path; got != "工具_收藏-开发" {
		t.Fatalf("nested path = %q", got)
	}
	if got := byName["顶层"].Path; got != "" {
		t.Fatalf("top level path = %q", got)
	}
}

func TestSanitizeFileName(t *testing.T) {
	cases := map[string]string{
		`a<b>c:d"e/f\g|h?i*j`: "a_b_c_d_e_f_g_h_i_j",
		"  .名称.  ":            "名称",
		"正常名称":                "正常名称",
	}
	for input, want := range cases {
		if got := sanitizeFileName(input); got != want {
			t.Fatalf("sanitizeFileName(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestExtractHost(t *testing.T) {
	cases := map[string]string{
		"https://www.example.com/path": "example.com",
		"http://example.com:8080/a":    "example.com",
		"example.com/plain":            "example.com",
		"":                             "",
	}
	for input, want := range cases {
		if got := extractHost(input); got != want {
			t.Fatalf("extractHost(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestCreateURLFileAvoidsDuplicateNames(t *testing.T) {
	dir := t.TempDir()
	createURLFile(dir, BookmarkInfo{Name: "同名", URL: "https://example.com/1"})
	createURLFile(dir, BookmarkInfo{Name: "同名", URL: "https://example.com/1"})
	names, err := filepath.Glob(filepath.Join(dir, "*.url"))
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 {
		t.Fatalf("files = %v", names)
	}
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "URL=https://example.com/1") {
			t.Fatalf("content of %s = %q", name, data)
		}
	}
}
