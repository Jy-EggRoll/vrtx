package logbuf

import "strings"

// 日志级别；配置校验、阈值过滤和日志页着色共用这一份定义。
const (
	LevelTrace Level = "trace"
	LevelDebug Level = "debug"
	LevelInfo  Level = "info"
	LevelWarn  Level = "warn"
	LevelError Level = "error"
	LevelFatal Level = "fatal"
)

// Ranks 把级别映射为可比较的序号，用于阈值过滤。
var Ranks = map[Level]int{
	LevelTrace: 0,
	LevelDebug: 1,
	LevelInfo:  2,
	LevelWarn:  3,
	LevelError: 4,
	LevelFatal: 5,
}

// ParseLevel 解析配置里的级别字符串，返回规范化后的级别与是否合法。
func ParseLevel(s string) (Level, bool) {
	lv := Level(strings.ToLower(strings.TrimSpace(s)))
	if _, ok := Ranks[lv]; !ok {
		return "", false
	}
	return lv, true
}
