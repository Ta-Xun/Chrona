package main

import (
	"sync/atomic"
	"time"
)

const wmPaperFrame = 0x8007

var paperFrameSequence uintptr

// The UI consumes at most one pending frame. Missed deadlines advance the
// current time-based curve instead of queueing stale work on the window thread.
type paperAnimation struct {
	sequence uintptr
	done     chan struct{}
	pending  *atomic.Bool
}

func (a *paperAnimation) begin(hwnd uintptr) {
	a.end()
	paperFrameSequence++
	sequence, done, pending := paperFrameSequence, make(chan struct{}), &atomic.Bool{}
	*a = paperAnimation{sequence, done, pending}
	go func() {
		ticker := time.NewTicker(time.Second / 60)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if pending.CompareAndSwap(false, true) {
					if ok, _, _ := postMessage.Call(hwnd, wmPaperFrame, sequence, 0); ok == 0 {
						pending.Store(false)
					}
				}
			}
		}
	}()
}

func (a *paperAnimation) consume(sequence uintptr) bool {
	if a.pending == nil || a.sequence != sequence {
		return false
	}
	a.pending.Store(false)
	return true
}

func (a *paperAnimation) end() {
	if a.done != nil {
		close(a.done)
		*a = paperAnimation{}
	}
}
