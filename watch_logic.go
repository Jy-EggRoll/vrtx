package main

import "strings"

func anyShortcutSrc(e ExtractConfig) bool {
	return e.Software || e.Recent || e.Office
}

func shortcutFlagsChanged(a, b ExtractConfig) bool {
	return a.Software != b.Software || a.System != b.System || a.Drives != b.Drives ||
		a.Recent != b.Recent || a.Office != b.Office
}

// diffDrives 求盘符列表的新增与移除差集。
// 盘符顺序本身稳定（C 永远在 D 前），无需排序即可得到确定性结果。
func diffDrives(oldDrives, newDrives []string) (added, removed []string) {
	oldSet := make(map[string]struct{}, len(oldDrives))
	for _, d := range oldDrives {
		oldSet[d] = struct{}{}
	}
	newSet := make(map[string]struct{}, len(newDrives))
	for _, d := range newDrives {
		if _, ok := oldSet[d]; !ok {
			added = append(added, d)
		}
		newSet[d] = struct{}{}
	}
	for _, d := range oldDrives {
		if _, ok := newSet[d]; !ok {
			removed = append(removed, d)
		}
	}
	return added, removed
}

// driveDisplay 将盘符字母列表格式化为可读文本（如 "E:\"、"无"）
func driveDisplay(drives []string) string {
	if len(drives) == 0 {
		return "无"
	}
	out := make([]string, len(drives))
	for i, d := range drives {
		out[i] = d + `:\`
	}
	return strings.Join(out, "、")
}
