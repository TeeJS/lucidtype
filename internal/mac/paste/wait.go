//go:build darwin

package paste

import "time"

// pollInterval is how often we re-check the clipboard's change counter.
// 15 ms matches waitClipboardChanged in the Windows build (cleanup.go).
const pollInterval = 15 * time.Millisecond

// waitForChange polls count() until it differs from before or the timeout
// passes. Returns true if it changed. Kept separate from the macOS calls
// (count is passed in) so it can be unit-tested with a fake counter.
func waitForChange(count func() int64, before int64, timeout, poll time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if count() != before {
			return true
		}
		time.Sleep(poll)
	}
	// One last look: the copy may have landed during the final sleep.
	return count() != before
}
