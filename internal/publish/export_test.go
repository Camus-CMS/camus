package publish

import (
	"context"
	"time"
)

// KeepUpcoming does what a round of the schedule does for the releases prepared ahead (see keepUpcoming).
func (p *Publisher) KeepUpcoming(ctx context.Context) error { return p.keepUpcoming(ctx) }

// HoldQueue keeps the preparations queued from now on waiting, once the one that runs is done, until the function it
// returns lets them run: a preparation that waits behind another.
func (p *Publisher) HoldQueue() func() {
	queue := &p.queue
	for {
		queue.mu.Lock()
		if !queue.running {
			queue.running = true
			queue.mu.Unlock()
			break
		}
		queue.mu.Unlock()
		time.Sleep(time.Millisecond)
	}
	return func() {
		queue.mu.Lock()
		queue.running = false
		queue.mu.Unlock()
		p.kick()
	}
}
