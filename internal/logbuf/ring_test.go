package logbuf

import (
	"testing"
	"time"
)

func appendN(r *Ring, n int) {
	for i := 0; i < n; i++ {
		r.Append("info", time.Unix(int64(i), 0), "msg")
	}
}

func TestAfterReturnsNewEntries(t *testing.T) {
	r := New(4)
	appendN(r, 3)

	entries, reset, last := r.After(1)
	if reset {
		t.Fatal("After(1) reset without dropped entries")
	}
	if last != 3 || len(entries) != 2 || entries[0].Seq != 2 || entries[1].Seq != 3 {
		t.Fatalf("After(1) = %+v last=%d", entries, last)
	}

	entries, reset, _ = r.After(3)
	if reset || len(entries) != 0 {
		t.Fatalf("After(3) = %+v reset=%v", entries, reset)
	}
}

func TestAfterResetsWhenEntriesWereDropped(t *testing.T) {
	r := New(2)
	appendN(r, 4)

	entries, reset, last := r.After(1)
	if !reset || last != 4 || len(entries) != 2 || entries[0].Seq != 3 {
		t.Fatalf("After(1) after overflow = %+v reset=%v last=%d", entries, reset, last)
	}
}

func TestAfterZeroReturnsSnapshot(t *testing.T) {
	r := New(2)
	appendN(r, 3)

	entries, reset, last := r.After(0)
	if reset || last != 3 || len(entries) != 2 || entries[0].Seq != 2 {
		t.Fatalf("After(0) = %+v reset=%v last=%d", entries, reset, last)
	}
	snapshot := r.Snapshot()
	if len(snapshot) != len(entries) || snapshot[1].Seq != entries[1].Seq {
		t.Fatalf("snapshot = %+v, After(0) = %+v", snapshot, entries)
	}
}

func TestAfterWithoutOverflow(t *testing.T) {
	r := New(4)
	appendN(r, 4)
	if _, reset, _ := r.After(1); reset {
		t.Fatal("After(1) reset although every entry since is kept")
	}
	if entries, reset, _ := r.After(3); reset || len(entries) != 1 || entries[0].Seq != 4 {
		t.Fatalf("After(3) = %+v reset=%v", entries, reset)
	}
}
