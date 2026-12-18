package fileutil

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	// Windows 将单个文件名限制为 255 个 UTF-16 码元。
	maxFileNameUTF16Units = 255
	// Win32 传统路径上限 MAX_PATH 为 260 个字符，其中包含结尾的 NUL。
	maxPathUTF16Units = 260
)

// UniquePath 返回一个尚不存在的路径，必要时追加 _1、_2……后缀。
// 文件名同时受 Windows 单文件名与 MAX_PATH 路径上限约束；只有确认路径不存在时才返回，
// 其他文件系统错误立即上报，避免对非法文件名反复追加后缀。
func UniquePath(path string) (string, error) {
	dir := filepath.Dir(path)
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(filepath.Base(path), ext)

	for i := 0; ; i++ {
		suffix := ""
		if i > 0 {
			suffix = fmt.Sprintf("_%d", i)
		}
		name, err := limitedFileName(dir, stem, suffix, ext)
		if err != nil {
			return "", err
		}
		candidate := filepath.Join(dir, name)
		_, err = os.Stat(candidate)
		switch {
		case err == nil:
			continue
		case errors.Is(err, fs.ErrNotExist):
			return candidate, nil
		default:
			return "", fmt.Errorf("检查目标是否存在失败：%w", err)
		}
	}
}

func limitedFileName(dir, stem, suffix, ext string) (string, error) {
	limit := availableFileNameUnits(dir)
	if limit <= 0 {
		return "", fmt.Errorf("目录路径过长：%q", dir)
	}
	budget := limit - utf16Units(suffix) - utf16Units(ext)
	if budget <= 0 {
		return "", fmt.Errorf("文件扩展名与去重后缀过长：%q", suffix+ext)
	}

	stem = strings.TrimRight(truncateUTF16Units(stem, budget), " .")
	if stem == "" {
		stem = truncateUTF16Units("file", budget)
	}
	return stem + suffix + ext, nil
}

// availableFileNameUnits 返回在不超出 MAX_PATH 且不超过单文件名上限时，
// 目录下还可用于文件名的 UTF-16 码元数。目录部分、一个分隔符和结尾 NUL 都计入路径。
func availableFileNameUnits(dir string) int {
	prefix := utf16Units(strings.TrimRight(dir, `/\`)) + 1
	return min(maxFileNameUTF16Units, maxPathUTF16Units-1-prefix)
}

func utf16Units(value string) int {
	units := 0
	for _, r := range value {
		if r > 0xFFFF {
			units += 2
		} else {
			units++
		}
	}
	return units
}

func truncateUTF16Units(value string, maxUnits int) string {
	if utf16Units(value) <= maxUnits {
		return value
	}

	units := 0
	for i, r := range value {
		width := 1
		if r > 0xFFFF {
			width = 2
		}
		if units+width > maxUnits {
			return value[:i]
		}
		units += width
	}
	return value
}
