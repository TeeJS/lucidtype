//go:build darwin

package hotkey

// Event is one key-down or key-up of a registered chord. It carries no data:
// which channel it arrived on (Keydown or Keyup) is the information.
type Event struct{}

// newEventChan returns a channel pair joined by an UNBOUNDED queue.
//
// Why: Carbon calls us on the macOS main thread, the same thread that draws
// every window. If that thread blocked waiting for LucidType to read the
// channel (say LucidType is busy transcribing), the whole UI would freeze.
// So the main thread only ever hands the event to `in`, which a helper
// goroutine always reads at once; the helper parks it in a slice until the
// app reads `out`. Same design as golang.design/x/hotkey.
func newEventChan() (chan<- Event, <-chan Event) {
	in, out := make(chan Event), make(chan Event)
	go func() {
		var q []Event
		for {
			if len(q) == 0 {
				e, ok := <-in
				if !ok {
					close(out)
					return
				}
				q = append(q, e)
				continue
			}
			select {
			case out <- q[0]:
				q = q[1:]
			case e, ok := <-in:
				if !ok {
					for _, e := range q { // deliver what's queued, then close
						out <- e
					}
					close(out)
					return
				}
				q = append(q, e)
			}
		}
	}()
	return in, out
}
