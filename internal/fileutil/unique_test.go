package fileutil

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestUniquePathShortensLongFileName(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, strings.Repeat("a", 400)+".url")

	got, err := UniquePath(original)
	if err != nil {
		t.Fatalf("UniquePath 返回错误：%v", err)
	}

	name := filepath.Base(got)
	if units, limit := utf16Units(name), availableFileNameUnits(dir); units > limit {
		t.Fatalf("文件名长度 %d 超过当前路径可用上限 %d", units, limit)
	}
	if !strings.HasSuffix(name, ".url") {
		t.Fatalf("文件名未保留扩展名：%q", name)
	}
	if !utf8.ValidString(name) {
		t.Fatalf("文件名不是合法 UTF-8：%q", name)
	}
	if _, err := os.Stat(got); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("返回值应指向不存在的路径，实际错误：%v", err)
	}
	if units := utf16Units(got); units > maxPathUTF16Units-1 {
		t.Fatalf("完整路径长度 %d 超过 MAX_PATH 上限", units)
	}
}

func TestUniquePathAddsSuffixWithinLengthLimit(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, strings.Repeat("a", 255)+".lnk")

	first, err := UniquePath(original)
	if err != nil {
		t.Fatalf("首次生成路径失败：%v", err)
	}
	if err := os.WriteFile(first, nil, 0644); err != nil {
		t.Fatalf("创建占位文件失败：%v", err)
	}

	second, err := UniquePath(original)
	if err != nil {
		t.Fatalf("生成去重路径失败：%v", err)
	}
	if second == first {
		t.Fatal("已存在同名文件时未追加去重后缀")
	}
	if !strings.HasSuffix(filepath.Base(second), "_1.lnk") {
		t.Fatalf("去重后缀不符合预期：%q", filepath.Base(second))
	}
	if units := utf16Units(filepath.Base(second)); units > availableFileNameUnits(dir) {
		t.Fatalf("去重后的文件名长度 %d 超过上限", units)
	}
}

func TestLimitedFileNameHonorsWindowsLimits(t *testing.T) {
	dir := `C:\Users\测试用户\AppData\Local\Temp\dev.eggroll.vrtx\Bookmarks`
	got, err := limitedFileName(dir, strings.Repeat("😀", 200), "_12", ".url")
	if err != nil {
		t.Fatalf("生成文件名失败：%v", err)
	}
	if units, limit := utf16Units(got), availableFileNameUnits(dir); units > limit {
		t.Fatalf("文件名长度 %d 超过当前路径可用上限 %d", units, limit)
	}
	if !utf8.ValidString(got) {
		t.Fatalf("文件名不是合法 UTF-8：%q", got)
	}
	if !strings.HasSuffix(got, "_12.url") {
		t.Fatalf("文件名未保留后缀和扩展名：%q", got)
	}
	if units := utf16Units(dir + `\` + got); units > maxPathUTF16Units-1 {
		t.Fatalf("完整路径长度 %d 超过 MAX_PATH 上限", units)
	}
}

func TestAvailableFileNameUnitsCapsAtComponentLimit(t *testing.T) {
	if got := availableFileNameUnits(`C:\`); got != maxFileNameUTF16Units {
		t.Fatalf("短目录下可用文件名长度应为 %d，实际为 %d", maxFileNameUTF16Units, got)
	}
}

func TestUniquePathReturnsNonNotExistError(t *testing.T) {
	dir := t.TempDir()

	_, err := UniquePath(filepath.Join(dir, "bad\x00name.url"))
	if err == nil {
		t.Fatal("路径检查遇到非法文件名时未返回错误")
	}
}
