package auth

import (
	"context"
	"log/slog"
	"net/netip"
	"sync"
	"time"
)

// Throttle slows down password guessing. The pair (name, address) is locked, not the name alone: otherwise somebody
// could lock a foreign account out for good by deliberate failed attempts. In addition there is an upper limit per
// address, so that a single machine cannot work through many names. An IPv6 address counts as its /64, the network a
// single connection usually gets whole: walking through its addresses gains nothing.
//
// Against guessing from many addresses at once there is a limit per account as well (CheckAccount, FailAccount), for
// the browsers in which the account has not signed in before. A browser in which it has carries a device cookie (see
// Sessions.KnowsDevice) and is spared, so that its owner gets in during an attack (OWASP: device cookies).
//
// A password or a code takes room in the counts before it is checked (Try), until it ends (see Attempt): requests sent
// at once would all pass a check of the locks before the first of them failed, and the check of a password waits for
// its turn (VerifyPassword), so that a burst of guesses would get past the limits.
//
// The counts live in the memory of the instance. One that shares them (Share) keeps them where every server that shares
// them sees them instead: then the limits hold for all of them together, however many replicas run, not for each of
// them. Its memory then remembers the locks the store reported until they end, so that a locked name or address costs
// the store nothing more, and counts on its own while the store fails.
type Throttle struct {
	mu                         sync.Mutex
	now                        func() time.Time
	pair, ip, account          map[string]*attempts
	maxPair, maxIP, maxAccount int
	window, lockFor            time.Duration
	lastClean                  time.Time
	shared                     *SharedAttempts
	lastWarn                   time.Time
}

type attempts struct {
	n     int
	first time.Time
	until time.Time // locked until
	// checking are the attempts being checked (see Throttle.Try), checkedAt when the last of them began
	checking  int
	checkedAt time.Time
}

// The kinds of count, as the shared store names them.
const (
	countPair    = "pair"
	countIP      = "ip"
	countAccount = "account"
)

// NewThrottle creates a throttle for failed sign-ins that reads the time from now.
func NewThrottle(now func() time.Time) *Throttle {
	return &Throttle{
		now:        now,
		pair:       map[string]*attempts{},
		ip:         map[string]*attempts{},
		account:    map[string]*attempts{},
		maxPair:    5,
		maxIP:      20,
		maxAccount: 10,
		window:     15 * time.Minute,
		lockFor:    15 * time.Minute,
	}
}

// Share counts the attempts in shared as well, with every server that shares it (see SharedAttempts).
func (t *Throttle) Share(shared *SharedAttempts) { t.shared = shared }

// network is what an address counts as: an IPv6 address its /64, an IPv4 address (also written as IPv6) itself.
func network(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	prefix, err := addr.WithZone("").Prefix(64)
	if err != nil {
		return ip
	}
	return prefix.String()
}

func (t *Throttle) get(m map[string]*attempts, k string) *attempts {
	a := m[k]
	if a == nil {
		a = &attempts{}
		m[k] = a
	}
	return a
}

// counted is a count of a Check, a Fail or a Try: in which map of the memory, under which kind and key in the shared
// store, and its limit.
type counted struct {
	counts map[string]*attempts
	kind   string
	key    string
	limit  int
}

func (t *Throttle) pairAndIP(user, ip string) []counted {
	ip = network(ip)
	return []counted{
		{counts: t.pair, kind: countPair, key: user + "|" + ip, limit: t.maxPair},
		{counts: t.ip, kind: countIP, key: ip, limit: t.maxIP},
	}
}

func (t *Throttle) ofAccount(user string) []counted {
	return []counted{{counts: t.account, kind: countAccount, key: user, limit: t.maxAccount}}
}

// Check says whether an attempt is allowed; otherwise how long one still has to wait.
func (t *Throttle) Check(ctx context.Context, user, ip string) (time.Duration, bool) {
	return t.check(ctx, t.pairAndIP(user, ip))
}

// CheckAccount says whether a browser in which the account has not signed in before may try it; otherwise how long it
// still has to wait. The name need not be that of an account: an unknown one is counted alike, so that the answer
// tells nobody which names exist.
func (t *Throttle) CheckAccount(ctx context.Context, user string) (time.Duration, bool) {
	return t.check(ctx, t.ofAccount(user))
}

// check says how long the longest lock of counts lasts, in the memory or, where that has none, in the shared store.
func (t *Throttle) check(ctx context.Context, counts []counted) (time.Duration, bool) {
	t.mu.Lock()
	t.clean(t.now())
	wait, ok := t.longest(counts)
	t.mu.Unlock()
	if !ok || t.shared == nil {
		return wait, ok
	}
	for _, count := range counts {
		until, err := t.shared.until(ctx, count.kind, count.key)
		if err != nil {
			t.warn(err)
			continue
		}
		t.remember(count, until)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.longest(counts)
}

// longest says how long the longest lock of counts still lasts (none: 0, true); t.mu is held.
func (t *Throttle) longest(counts []counted) (time.Duration, bool) {
	now := t.now()
	var wait time.Duration
	for _, c := range counts {
		if a := c.counts[c.key]; a != nil && now.Before(a.until) && a.until.Sub(now) > wait {
			wait = a.until.Sub(now)
		}
	}
	return wait, wait == 0
}

// remember keeps a lock the shared store knows in the memory, until it ends.
func (t *Throttle) remember(count counted, until time.Time) {
	if !until.After(t.now()) {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if tries := t.get(count.counts, count.key); until.After(tries.until) {
		tries.until = until
	}
}

// Fail counts a failed attempt.
func (t *Throttle) Fail(ctx context.Context, user, ip string) {
	t.fail(ctx, t.pairAndIP(user, ip))
}

// FailAccount counts a failed attempt from a browser in which the account has not signed in before. A success does not
// reset it: whoever guesses from many addresses must not get a fresh start whenever the owner signs in.
func (t *Throttle) FailAccount(ctx context.Context, user string) {
	t.fail(ctx, t.ofAccount(user))
}

// fail counts in the shared store where there is one, and in the memory where there is none or it failed: a count of
// the memory beside the shared one would lock a pair that a success on another server has set free.
func (t *Throttle) fail(ctx context.Context, counts []counted) {
	now := t.now()
	for _, count := range counts {
		if t.shared != nil {
			until, err := t.shared.fail(ctx, now, t.window, t.lockFor, count.kind, count.key, count.limit)
			if err == nil {
				t.remember(count, until)
				continue
			}
			t.warn(err)
		}
		t.mu.Lock()
		t.get(count.counts, count.key).bump(now, t.window, t.lockFor, count.limit)
		t.mu.Unlock()
	}
}

// bump counts a failed attempt at now: the count starts afresh once window has passed since its first attempt, and at
// limit it is locked for lockFor and starts afresh.
func (tries *attempts) bump(now time.Time, window, lockFor time.Duration, limit int) {
	if now.Sub(tries.first) > window {
		tries.n, tries.first = 0, now
	}
	if tries.n == 0 {
		tries.first = now
	}
	tries.n++
	if tries.n >= limit {
		tries.until = now.Add(lockFor)
		tries.n = 0
	}
}

// Success forgets the failed attempts of the pair.
func (t *Throttle) Success(ctx context.Context, user, ip string) {
	t.forget(ctx, t.pairAndIP(user, ip)[0])
}

// forget throws a count away, in the memory and in the shared store.
func (t *Throttle) forget(ctx context.Context, count counted) {
	t.mu.Lock()
	delete(count.counts, count.key)
	t.mu.Unlock()
	if t.shared != nil {
		if err := t.shared.forget(ctx, count.kind, count.key); err != nil {
			t.warn(err)
		}
	}
}

// The limits that refuse an attempt (see Try), as the logs name them.
const (
	LimitAddress = "address" // the pair of name and address, or the address
	LimitAccount = "account" // the name, from the browsers it has not signed in in before
)

// checkTime is the longest an attempt is checked: one that has not ended by then (its server stopped) no longer
// takes room. busyWait is how long one waits for whom the attempts being checked leave no room.
const (
	checkTime = time.Minute
	busyWait  = 5 * time.Second
)

// Attempt is an attempt at a password or a code that Try counted before it is checked: it takes room until it ends,
// with Failed where it was wrong, Succeeded where it was right, and Withdraw where it was none (the account could not
// be read, say).
type Attempt struct {
	throttle *Throttle
	taken    []taken
}

// taken is a count an attempt takes room in: at when, and in the shared store or in the memory.
type taken struct {
	count  counted
	at     time.Time
	shared bool
}

// Try counts an attempt of the name from the address before it is checked: against the pair and the address, and
// with account against the name from anywhere as well (see CheckAccount). Where one of them is locked, or the failed
// attempts and those still being checked leave it no room, it counts nothing and returns nil, how long to wait and
// which limit it is (LimitAddress, LimitAccount). So however many are sent at once, no more are checked than the
// limits let fail.
func (t *Throttle) Try(ctx context.Context, user, ip string, account bool) (*Attempt, time.Duration, string) {
	counts := t.pairAndIP(user, ip)
	if account {
		counts = append(counts, t.ofAccount(user)...)
	}
	attempt := &Attempt{throttle: t}
	for _, count := range counts {
		took, wait := t.take(ctx, count)
		if wait > 0 {
			attempt.Withdraw(ctx)
			if count.kind == countAccount {
				return nil, wait, LimitAccount
			}
			return nil, wait, LimitAddress
		}
		attempt.taken = append(attempt.taken, took)
	}
	return attempt, 0, ""
}

// take takes room for an attempt in count; where there is none, how long to wait. A lock the memory knows answers at
// once; otherwise the shared store counts, where there is one, and the memory where there is none or it failed (see
// fail).
func (t *Throttle) take(ctx context.Context, count counted) (taken, time.Duration) {
	now := t.now()
	t.mu.Lock()
	t.clean(now)
	wait, open := t.longest([]counted{count})
	t.mu.Unlock()
	if !open {
		return taken{}, wait
	}
	if t.shared != nil {
		tries, wait, err := t.shared.take(ctx, now, t.window, t.lockFor, count.kind, count.key, count.limit)
		if err == nil {
			t.remember(count, tries.until)
			if wait > 0 {
				return taken{}, wait
			}
			return taken{count: count, at: now, shared: true}, 0
		}
		t.warn(err)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if wait := t.get(count.counts, count.key).take(now, t.window, count.limit); wait > 0 {
		return taken{}, wait
	}
	return taken{count: count, at: now}, 0
}

// Failed ends an attempt that was wrong: it counts as a failed one (see Fail), and the attempt that reaches a limit
// locks the count.
func (a *Attempt) Failed(ctx context.Context) { a.end(ctx, true, false) }

// Succeeded ends an attempt that was right: the failed attempts of the pair are forgotten (see Success), and the other
// counts no longer hold it.
func (a *Attempt) Succeeded(ctx context.Context) { a.end(ctx, false, true) }

// Withdraw ends what was no attempt: no count holds it any longer.
func (a *Attempt) Withdraw(ctx context.Context) { a.end(ctx, false, false) }

// end ends the attempt in every count it took room in, once.
func (a *Attempt) end(ctx context.Context, failed, succeeded bool) {
	for _, took := range a.taken {
		if succeeded && took.count.kind == countPair {
			a.throttle.forget(ctx, took.count)
		} else {
			a.throttle.end(ctx, took, failed)
		}
	}
	a.taken = nil
}

// end ends an attempt in a count it took room in, where it took it, as failed or not.
func (t *Throttle) end(ctx context.Context, took taken, failed bool) {
	now, count := t.now(), took.count
	if took.shared {
		tries, err := t.shared.end(ctx, now, took.at, t.window, t.lockFor, count.kind, count.key, count.limit, failed)
		if err == nil {
			t.remember(count, tries.until)
			return
		}
		// it takes room in the store until checkTime has passed; a failure the memory counts, as fail does
		t.warn(err)
		if failed {
			t.mu.Lock()
			t.get(count.counts, count.key).bump(now, t.window, t.lockFor, count.limit)
			t.mu.Unlock()
		}
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.get(count.counts, count.key).end(now, took.at, t.window, t.lockFor, count.limit, failed)
}

// take takes room at now for an attempt where the count is not locked, and where the failed attempts and those being
// checked leave some; otherwise it says how long to wait.
func (tries *attempts) take(now time.Time, window time.Duration, limit int) time.Duration {
	if now.Before(tries.until) {
		return tries.until.Sub(now)
	}
	if now.Sub(tries.checkedAt) > checkTime { // their server stopped before they ended
		tries.checking = 0
	}
	if now.Sub(tries.first) > window {
		tries.n = 0
	}
	if tries.n+tries.checking >= limit {
		return busyWait
	}
	tries.checking++
	tries.checkedAt = now
	return 0
}

// end ends at now an attempt that took room at when, where its room was not given up (see take), and counts it where
// it failed (see bump).
func (tries *attempts) end(now, at time.Time, window, lockFor time.Duration, limit int, failed bool) {
	if tries.checking > 0 && now.Sub(at) <= checkTime {
		tries.checking--
	}
	if failed {
		tries.bump(now, window, lockFor, limit)
	}
}

// warn says that the shared store failed, at most once a minute: until it works again, the limits count in the
// memory of this instance alone.
func (t *Throttle) warn(err error) {
	t.mu.Lock()
	now := t.now()
	if now.Sub(t.lastWarn) < time.Minute {
		t.mu.Unlock()
		return
	}
	t.lastWarn = now
	t.mu.Unlock()
	slog.Default().Warn("the shared counts of the sign-in limits failed: this server counts alone", "err", err)
}

// clean throws away expired entries so that memory does not grow with every foreign address.
func (t *Throttle) clean(now time.Time) {
	if now.Sub(t.lastClean) < time.Minute {
		return
	}
	t.lastClean = now
	for _, m := range []map[string]*attempts{t.pair, t.ip, t.account} {
		for k, a := range m {
			if now.After(a.until) && now.Sub(a.first) > t.window && now.Sub(a.checkedAt) > checkTime {
				delete(m, k)
			}
		}
	}
}
