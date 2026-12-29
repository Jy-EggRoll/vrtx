package main

import (
	"strings"
	"testing"
)

func TestAutoStartScriptUsesCoreMode(t *testing.T) {
	script := autoStartScript()
	if !strings.Contains(script, "$action = New-ScheduledTaskAction -Execute $exe -Argument '--core'") {
		t.Fatalf("自启动任务未显式传递核心参数：\n%s", script)
	}
	if !strings.Contains(script, "Register-ScheduledTask -TaskName 'VRTX' -Action $action") ||
		!strings.Contains(script, "-Force | Out-Null") {
		t.Fatalf("自启动任务未覆盖同名旧任务：\n%s", script)
	}
}
