//go:build darwin

package paste

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestWaitForChangeSeesChange(t *testing.T) {
	var n atomic.Int64
	go func() { time.Sleep(40 * time.Millisecond); n.Add(1) }()
	if !waitForChange(n.Load, 0, time.Second, time.Millisecond) {
		t.Fatal("change not seen")
	}
}

func TestWaitForChangeTimesOut(t *testing.T) {
	var n atomic.Int64
	start := time.Now()
	if waitForChange(n.Load, 0, 60*time.Millisecond, 5*time.Millisecond) {
		t.Fatal("reported a change that never happened")
	}
	if d := time.Since(start); d < 60*time.Millisecond || d > 500*time.Millisecond {
		t.Errorf("timeout took %v, want about 60ms", d)
	}
}

// A change that is already there (counter moved before we started waiting)
// must count: the guard compares against the value read BEFORE Cmd+C.
func TestWaitForChangeAlreadyChanged(t *testing.T) {
	var n atomic.Int64
	n.Store(7)
	if !waitForChange(n.Load, 6, 0, time.Millisecond) {
		t.Fatal("already-changed counter not seen with zero timeout")
	}
}
