package server

import (
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/camus-cms/camus/internal/telemetry"
)

// Standby is the handler of an editorial server that is one of several replicas (editorial.leader, see package leader).
// Until it leads, it answers the probes, alive and ready (a standby is fit, and a rollout waits for its replicas to be
// ready), and every other request with 503; in Kubernetes the Service leads to the leader alone. Then it hands every
// request to the editorial server (Serve), as long as Valid says the lease is still its own.
//
// With a lease in a bucket the platform sends requests to a replica that stands by as well (a new one on a deploy,
// one it started from nothing): such a request says that this replica is wanted (Wanted), and waits up to Hold for it
// to lead before it gets the 503; on a leader woken after a pause it waits as long for the lease to be renewed. Idle
// tells the leader how long it has had no request, after which it hands the lease on to the replica that waits (see
// leader.Elector.HandOver) and, longer, rests (see leader.RestAfter). A wake (WakePath) does not count: a timer of the
// platform calls it every few minutes, when nobody works, and the leader does what is due in its rest.
type Standby struct {
	Valid  func() bool   // nil: always
	Wanted func()        // hears of every request but the probes while the replica stands by; nil: nobody
	Hold   time.Duration // how long such a request waits for the replica to lead; 0: not at all

	next     atomic.Pointer[http.Handler]
	once     sync.Once
	serving  chan struct{} // closed by Serve
	lastSeen atomic.Int64  // when the last request but the probes and the wakes came, in nanoseconds since started
	started  time.Time
}

// NewStandby is a Standby, idle since now.
func NewStandby() *Standby {
	return &Standby{serving: make(chan struct{}), started: time.Now()}
}

// Serve hands the requests to next from now on, and to those that wait.
func (s *Standby) Serve(next http.Handler) {
	s.next.Store(&next)
	s.once.Do(func() {
		if s.serving != nil { // a Standby made without NewStandby holds no request
			close(s.serving)
		}
	})
}

// Idle is how long the replica has had no request but the probes and the wakes.
func (s *Standby) Idle() time.Duration {
	return time.Since(s.started) - time.Duration(s.lastSeen.Load())
}

func (s *Standby) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	probe := r.URL.Path == telemetry.HealthPath || r.URL.Path == telemetry.ReadyPath
	if !probe && r.URL.Path != WakePath {
		s.lastSeen.Store(int64(time.Since(s.started)))
	}
	next := s.next.Load()
	if next == nil && !probe {
		if s.Wanted != nil {
			s.Wanted()
		}
		if s.Hold > 0 {
			timer := time.NewTimer(s.Hold)
			select {
			case <-s.serving:
			case <-timer.C:
			case <-r.Context().Done():
			}
			timer.Stop()
			next = s.next.Load()
		}
	}
	if next != nil {
		if s.Valid != nil && !s.Valid() && !s.awaitValid(r) {
			http.Error(w, "the lease of this replica ran out: another one works now", http.StatusServiceUnavailable)
			return
		}
		(*next).ServeHTTP(w, r)
		return
	}
	if probe {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.Header().Set("Retry-After", "5")
	http.Error(w, "standing by: another replica works as the editorial server", http.StatusServiceUnavailable)
}

// awaitValid waits up to Hold for the lease to be valid again, as it is once a leader woken after a pause renewed it.
func (s *Standby) awaitValid(r *http.Request) bool {
	if s.Hold <= 0 {
		return false
	}
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	timer := time.NewTimer(s.Hold)
	defer timer.Stop()
	for {
		select {
		case <-ticker.C:
			if s.Valid() {
				return true
			}
		case <-timer.C:
			return false
		case <-r.Context().Done():
			return false
		}
	}
}
