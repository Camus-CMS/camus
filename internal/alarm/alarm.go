// Package alarm lets something from outside wake the loops of the editorial server that work at times: the releases
// that go live at their time, the deadlines of the approvals, the e-mails collected for a day, the announcements to the
// subscribers, the e-mails and the events of the plugins that wait, the times of their schedules. On a platform that
// stops a server nobody uses (scale to zero), nothing of that comes by itself: a timer of the platform calls the
// editorial server now and then (POST /_camus/wake, see server/wake.go), which rings the Clock. Every loop then does
// a round at once, and Ring returns once each has done one that began after it was rung, with the time each is due
// next: the request lasts as long as the work, which a platform that gives a server its CPU only while it answers
// needs, and its answer says when to call again.
//
// A loop takes part by sleeping through its Loop (Sleep) instead of a timer of its own. A nil Clock and a nil Loop
// sleep as a timer does, so a loop runs as before without one.
package alarm

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"
)

// Clock is what rings the loops that take part (see Loop and Ring).
type Clock struct {
	mu    sync.Mutex
	loops []*Loop
}

// Loop is one loop that works at times: it does a round, then sleeps (Sleep) until its time, a ring of the Clock, or
// something else wakes it.
type Loop struct {
	clock *Clock
	name  string
	ring  chan struct{} // a ring that came, buffered: one that comes during a round makes the next begin at once

	mu      sync.Mutex
	began   uint64        // the rounds begun: the first at once, then one with every wake from Sleep
	ended   uint64        // the rounds ended: one with every Sleep
	stopped bool          // its context ended: it does no more
	due     time.Time     // when its work is due, as its last round found (zero: none is known; it only looks again)
	changed chan struct{} // closed and replaced whenever a round ends or the loop stops
}

// Due is when a loop is due next (zero: no work is known that waits for a time).
type Due struct {
	Loop string    `json:"loop"`
	Next time.Time `json:"next,omitzero"`
}

// Loop is the loop of that name, which begins its first round now. A nil Clock gives a nil Loop.
func (c *Clock) Loop(name string) *Loop {
	if c == nil {
		return nil
	}
	loop := &Loop{clock: c, name: name, ring: make(chan struct{}, 1), began: 1, changed: make(chan struct{})}
	c.mu.Lock()
	c.loops = append(c.loops, loop)
	c.mu.Unlock()
	return loop
}

// Sleep ends a round of the loop: it waits for wait (none at all for 0 or less, for ever for Forever), until the clock
// rings, or until other says something changed (nil: nothing does). due is when its work is due, for Ring to tell
// (zero: no work waits for a time; the loop only looks again). It returns false when ctx ended. A nil Loop waits as a
// timer.
func (l *Loop) Sleep(ctx context.Context, wait time.Duration, due time.Time, other <-chan struct{}) bool {
	var ring chan struct{}
	if l != nil {
		ring = l.ring
		l.endRound(due)
	}
	var timeout <-chan time.Time
	if wait != Forever {
		timer := time.NewTimer(max(wait, 0))
		defer timer.Stop()
		timeout = timer.C
	}
	select {
	case <-ctx.Done():
		if l != nil {
			l.stop()
		}
		return false
	case <-timeout:
	case <-ring:
	case <-other:
	}
	if l != nil { // due stays what the last round found: woken at once, the loop is in its next round when Ring reads
		l.mu.Lock()
		l.began++
		l.mu.Unlock()
	}
	return true
}

// Forever is a wait of Sleep without an end: the loop sleeps until it is woken.
const Forever time.Duration = -1 << 63

// Stop says that the loop does no more, for a loop that ends other than in Sleep (defer it): the clock rings it no
// more. A nil Loop does nothing.
func (l *Loop) Stop() {
	if l != nil {
		l.stop()
	}
}

func (l *Loop) endRound(due time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ended, l.due = l.began, due
	close(l.changed)
	l.changed = make(chan struct{})
}

func (l *Loop) stop() {
	l.mu.Lock()
	if !l.stopped {
		l.stopped = true
		close(l.changed)
		l.changed = make(chan struct{})
	}
	l.mu.Unlock()
	l.clock.mu.Lock()
	defer l.clock.mu.Unlock()
	l.clock.loops = slices.DeleteFunc(l.clock.loops, func(other *Loop) bool { return other == l })
}

// Ring wakes every loop and waits until each has done a round that began after the call (one in the middle of a round
// ends it first, then begins another) or has stopped, or until ctx ends. It returns when each loop is due next, by the
// name of the loop, and ctx.Err() when ctx ended first, with what was known by then.
func (c *Clock) Ring(ctx context.Context) ([]Due, error) {
	c.mu.Lock()
	loops := slices.Clone(c.loops)
	c.mu.Unlock()
	targets := make([]uint64, len(loops))
	for i, loop := range loops {
		loop.mu.Lock()
		targets[i] = loop.began + 1
		loop.mu.Unlock()
		select {
		case loop.ring <- struct{}{}:
		default: // rung already: the round that ring begins is late enough
		}
	}
	var err error
	dues := make([]Due, 0, len(loops))
	for i, loop := range loops {
		for err == nil {
			loop.mu.Lock()
			done, changed := loop.stopped || loop.ended >= targets[i], loop.changed
			loop.mu.Unlock()
			if done {
				break
			}
			select {
			case <-ctx.Done():
				err = ctx.Err()
			case <-changed:
			}
		}
		loop.mu.Lock()
		if !loop.stopped {
			dues = append(dues, Due{Loop: loop.name, Next: loop.due})
		}
		loop.mu.Unlock()
	}
	slices.SortFunc(dues, func(a, b Due) int { return cmp.Compare(a.Loop, b.Loop) })
	return dues, err
}

// Next is the earliest time among dues (zero: none is due at a time).
func Next(dues []Due) time.Time {
	var next time.Time
	for _, due := range dues {
		if !due.Next.IsZero() && (next.IsZero() || due.Next.Before(next)) {
			next = due.Next
		}
	}
	return next
}
