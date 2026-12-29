package main

import (
	"reflect"
	"testing"
)

func TestDiffDrives(t *testing.T) {
	added, removed := diffDrives([]string{"C", "D", "E"}, []string{"C", "E", "F"})
	if !reflect.DeepEqual(added, []string{"F"}) || !reflect.DeepEqual(removed, []string{"D"}) {
		t.Fatalf("diffDrives = +%v -%v", added, removed)
	}
	if added, removed := diffDrives(nil, []string{"C"}); !reflect.DeepEqual(added, []string{"C"}) || len(removed) != 0 {
		t.Fatalf("initial diff = +%v -%v", added, removed)
	}
	if added, removed := diffDrives([]string{"C"}, []string{"C"}); len(added)+len(removed) != 0 {
		t.Fatalf("unchanged diff = +%v -%v", added, removed)
	}
}

func TestDriveDisplay(t *testing.T) {
	if got := driveDisplay(nil); got != "无" {
		t.Fatalf("empty display = %q", got)
	}
	if got := driveDisplay([]string{"C", "E"}); got != `C:\、E:\` {
		t.Fatalf("drive display = %q", got)
	}
}

func TestShortcutFlagsChanged(t *testing.T) {
	base := ExtractConfig{Software: true, System: true}
	if shortcutFlagsChanged(base, base) {
		t.Fatal("identical config reported as changed")
	}
	next := base
	next.Drives = true
	if !shortcutFlagsChanged(base, next) {
		t.Fatal("drive flag change not detected")
	}
	if anyShortcutSrc(ExtractConfig{System: true, Drives: true}) {
		t.Fatal("system/drives should not require shortcut source directories")
	}
	if !anyShortcutSrc(ExtractConfig{Office: true}) {
		t.Fatal("office should require shortcut source directories")
	}
}
