package ui

import (
	"strings"
	"testing"
	"time"

	"vrtx/internal/logbuf"
)

func entry(seq uint64, msg string) logbuf.Entry {
	return logbuf.Entry{Seq: seq, Level: "info", Time: time.Unix(int64(seq), 0), Msg: msg}
}

func TestNewestFirstReversesOrder(t *testing.T) {
	got := newestFirst([]logbuf.Entry{entry(1, "a"), entry(2, "b"), entry(3, "c")})
	if len(got) != 3 || got[0].Seq != 3 || got[2].Seq != 1 {
		t.Fatalf("newestFirst = %+v", got)
	}
}

func TestAppendLogEntriesPrependsOnlyNewEntries(t *testing.T) {
	current := []logbuf.Entry{entry(3, "c"), entry(2, "b"), entry(1, "a")}
	added := []logbuf.Entry{entry(2, "b"), entry(3, "c"), entry(4, "d"), entry(5, "e")}
	got := appendLogEntries(current, added, 10)
	if len(got) != 5 || got[0].Seq != 5 || got[1].Seq != 4 || got[2].Seq != 3 || got[4].Seq != 1 {
		t.Fatalf("appendLogEntries = %+v", got)
	}
}

func TestAppendLogEntriesIgnoresStaleAndRespectsLimit(t *testing.T) {
	current := []logbuf.Entry{entry(2, "b"), entry(1, "a")}
	if got := appendLogEntries(current, []logbuf.Entry{entry(1, "a"), entry(2, "b")}, 10); len(got) != 2 || got[0].Seq != 2 {
		t.Fatalf("stale append = %+v", got)
	}
	got := appendLogEntries(current, []logbuf.Entry{entry(3, "c"), entry(4, "d")}, 3)
	if len(got) != 3 || got[0].Seq != 4 || got[1].Seq != 3 || got[2].Seq != 2 {
		t.Fatalf("limited append = %+v", got)
	}
}

func TestFormatLogEntries(t *testing.T) {
	ts := time.Date(2026, 5, 1, 8, 30, 5, 0, time.Local)
	entries := []logbuf.Entry{
		{Seq: 2, Level: "warn", Time: ts, Msg: "第二条"},
		{Seq: 1, Level: "info", Time: ts, Msg: "第一条"},
	}
	got := formatLogEntries(entries)
	if !strings.Contains(got, "WARN  2026-05-01 08:30:05  第二条") ||
		!strings.Contains(got, "INFO  2026-05-01 08:30:05  第一条") ||
		!strings.Contains(got, "\r\n") {
		t.Fatalf("formatLogEntries = %q", got)
	}
}
