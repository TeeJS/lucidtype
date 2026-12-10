//go:build darwin

package main

import (
	"path/filepath"
	"testing"
)

// A second acquire with the same config is refused while the first holds
// the lock (flock locks per open file, so this works inside one process),
// and allowed again once the first lets go.
func TestSingleInstanceMac(t *testing.T) {
	saved := singleInstanceLock
	t.Cleanup(func() { singleInstanceLock = saved })

	cfg := filepath.Join(t.TempDir(), "config.json")
	if !acquireSingleInstance(cfg) {
		t.Fatal("first acquire refused")
	}
	first := singleInstanceLock
	if acquireSingleInstance(cfg) {
		t.Fatal("second acquire allowed while the first holds the lock")
	}
	first.Close() // what process exit does
	if !acquireSingleInstance(cfg) {
		t.Fatal("acquire refused after the first copy let go")
	}
	singleInstanceLock.Close()
	if !acquireSingleInstance(filepath.Join(t.TempDir(), "other", "config.json")) {
		t.Fatal("a different config was refused")
	}
	singleInstanceLock.Close()
}
