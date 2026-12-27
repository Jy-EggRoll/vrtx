package main

import (
	"testing"

	"vrtx/internal/launch"
)

func TestRunDispatchesRole(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		want     string
		wantOpts launch.Options
	}{
		{"默认核心", nil, "core", launch.Options{}},
		{"显式核心", []string{"--core"}, "core", launch.Options{}},
		{"设置界面", []string{"--settings"}, "settings", launch.Options{Page: launch.PageSettings}},
		{"日志页", []string{"--settings", "--page=logs"}, "settings", launch.Options{Page: launch.PageLogs}},
		{"检查更新", []string{"--settings", "--page=settings", "--check-updates"}, "settings", launch.Options{Page: launch.PageSettings, CheckUpdates: true}},
		{"维护参数", []string{"--cleanup-bridge"}, "maintenance", launch.Options{}},
		{"维护优先", []string{"--settings", "--cleanup-bridge"}, "maintenance", launch.Options{}},
		{"未知参数", []string{"--cleanup-bridge-all"}, "core", launch.Options{}},
	}
	for _, tc := range cases {
		var calls []string
		var gotOpts launch.Options
		run(tc.args, runners{
			core:        func() { calls = append(calls, "core") },
			settings:    func(o launch.Options) { calls = append(calls, "settings"); gotOpts = o },
			maintenance: func() { calls = append(calls, "maintenance") },
		})
		if len(calls) != 1 || calls[0] != tc.want {
			t.Fatalf("%s: run(%v) called %v, want %s", tc.name, tc.args, calls, tc.want)
		}
		if tc.want == "settings" && gotOpts != tc.wantOpts {
			t.Fatalf("%s: settings options = %+v, want %+v", tc.name, gotOpts, tc.wantOpts)
		}
	}
}
