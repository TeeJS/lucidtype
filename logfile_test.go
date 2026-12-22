package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTrimLogLines(t *testing.T) {
	cutoff := time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local)
	in := "2026/12/01 09:00:00.000001 old\n" +
		"  more of the old message\n" +
		"2026/12/15 12:00:00.000001 kept\n" +
		"  and its second line\n" +
		"2026/12/22 08:00:00.000001 new\n"
	want := "2026/12/15 12:00:00.000001 kept\n" +
		"  and its second line\n" +
		"2026/12/22 08:00:00.000001 new\n"
	if got := string(trimLogLines([]byte(in), cutoff)); got != want {
		t.Errorf("got %q", got)
	}
}

func TestLogFileTrimKeepsWriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "debug.log")
	l, err := openLogFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { l.f.Close() }()
	l.Write([]byte("2000/01/01 00:00:00 old\n"))
	l.Write([]byte("2100/01/01 00:00:00 new\n"))
	if err := l.trim(time.Now()); err != nil {
		t.Fatal(err)
	}
	l.Write([]byte("2100/01/02 00:00:00 after\n"))
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "2100/01/01 00:00:00 new\n2100/01/02 00:00:00 after\n"; string(got) != want {
		t.Errorf("got %q", got)
	}
}
