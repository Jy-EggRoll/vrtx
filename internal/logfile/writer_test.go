package logfile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestWriterRotatesAtLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vrtx.log")
	w := New(path, 10)
	if _, err := w.Write([]byte("1234567890")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}

	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(current) != "abc" {
		t.Fatalf("current log = %q", current)
	}
	rotated, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatal(err)
	}
	if string(rotated) != "1234567890" {
		t.Fatalf("rotated log = %q", rotated)
	}
}

func TestWriterContinuesAfterRotationFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vrtx.log")
	w := New(path, 5)
	if _, err := w.Write([]byte("1234567890")); err != nil {
		t.Fatal(err)
	}
	// 把轮转目标占成目录，Rename 会失败，此时应继续追加原文件。
	if err := os.Mkdir(path+".1", 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(data), "abc") {
		t.Fatalf("log = %q", data)
	}
}

func TestWriterConcurrentWritesStayWhole(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vrtx.log")
	w := New(path, 1<<20)
	const writers, lines = 8, 20
	var group sync.WaitGroup
	for i := range writers {
		group.Add(1)
		go func(id int) {
			defer group.Done()
			for j := range lines {
				if _, err := w.Write([]byte(fmt.Sprintf("w%d-%d\n", id, j))); err != nil {
					t.Errorf("write: %v", err)
				}
			}
		}(i)
	}
	group.Wait()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(data), "\n"); got != writers*lines {
		t.Fatalf("line count = %d, want %d", got, writers*lines)
	}
}

func TestNewReadsExistingSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vrtx.log")
	if err := os.WriteFile(path, []byte("12345"), 0644); err != nil {
		t.Fatal(err)
	}
	w := New(path, 5)
	if _, err := w.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "x" {
		t.Fatalf("existing size was not taken into account: %q", data)
	}
}
