package leader

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeAPI is the part of an API server of Kubernetes the election uses: objects by path, with a resourceVersion that
// changes with every write and a conflict for a write with an older one.
type fakeAPI struct {
	mu      sync.Mutex
	objects map[string]map[string]any
	version int
}

func newFakeAPI(t *testing.T) *httptest.Server {
	api := &fakeAPI{objects: map[string]map[string]any{}}
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)
	return server
}

func (a *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	status := func(code int, msg string) {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]any{"kind": "Status", "code": code, "message": msg})
	}
	var body map[string]any
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			status(http.StatusBadRequest, err.Error())
			return
		}
	}
	path := r.URL.Path
	switch r.Method {
	case http.MethodGet:
		object, ok := a.objects[path]
		if !ok {
			status(http.StatusNotFound, "not found")
			return
		}
		_ = json.NewEncoder(w).Encode(object)
		return
	case http.MethodPost:
		meta := body["metadata"].(map[string]any)
		path += "/" + meta["name"].(string)
		if _, ok := a.objects[path]; ok {
			status(http.StatusConflict, "already exists")
			return
		}
	case http.MethodPut:
		current, ok := a.objects[path]
		if !ok {
			status(http.StatusNotFound, "not found")
			return
		}
		was := current["metadata"].(map[string]any)["resourceVersion"]
		if body["metadata"].(map[string]any)["resourceVersion"] != was {
			status(http.StatusConflict, "the object has been modified")
			return
		}
	default:
		status(http.StatusMethodNotAllowed, r.Method)
		return
	}
	a.version++
	body["metadata"].(map[string]any)["resourceVersion"] = strconv.Itoa(a.version)
	a.objects[path] = body
	_ = json.NewEncoder(w).Encode(body)
}

// cuttable fails every request while cut: a replica cut off from the API server.
type cuttable struct {
	cut atomic.Bool
}

func (c *cuttable) RoundTrip(r *http.Request) (*http.Response, error) {
	if c.cut.Load() {
		return nil, errors.New("cut off")
	}
	return http.DefaultTransport.RoundTrip(r)
}

// replica is an Elector with short times, and the line it is cut off by.
type replica struct {
	*Elector
	line *cuttable
}

func newReplica(server *httptest.Server, name string) replica {
	line := &cuttable{}
	cluster := &Cluster{URL: server.URL, Namespace: "camus", Client: &http.Client{Transport: line}}
	elector := New(cluster, Config{
		Lease: "camus-editorial", Service: "camus-editorial", Identity: name, Address: "10.42.0." + name[len(name)-1:],
		Port: 8080,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	elector.duration, elector.deadline, elector.retry = 400*time.Millisecond, 250*time.Millisecond, 20*time.Millisecond
	return replica{Elector: elector, line: line}
}

// acquire lets r campaign in the background: the channel receives once it leads (nil) or ctx ended.
func acquire(ctx context.Context, r replica) <-chan error {
	done := make(chan error, 1)
	go func() { done <- r.Acquire(ctx) }()
	return done
}

func TestOneLeadsUntilItHandsOn(t *testing.T) {
	server := newFakeAPI(t)
	one, two := newReplica(server, "pod-1"), newReplica(server, "pod-2")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := one.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	twoLeads := acquire(ctx, two)
	select {
	case err := <-twoLeads:
		t.Fatalf("the second replica leads while the first renews the lease (%v)", err)
	case <-time.After(3 * one.duration):
	}
	handedOn := time.Now()
	if err := one.Release(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-twoLeads:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(one.duration):
		t.Fatal("the second replica did not take the lease that was handed on")
	}
	if waited := time.Since(handedOn); waited > one.duration/2 {
		t.Errorf("the second replica took %v to take over: not at its next look", waited)
	}
	select {
	case <-one.Lost():
		t.Error("handing the lease on counts as losing it")
	default:
	}
	if err := two.Release(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestCutOffLeaderGivesUpBeforeAnotherBegins(t *testing.T) {
	server := newFakeAPI(t)
	one, two := newReplica(server, "pod-1"), newReplica(server, "pod-2")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := one.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	twoLeads := acquire(ctx, two)
	time.Sleep(5 * one.retry) // two has seen the lease
	one.line.cut.Store(true)
	var gaveUp time.Time
	select {
	case <-one.Lost():
		gaveUp = time.Now()
	case <-time.After(2 * one.duration):
		t.Fatal("the leader cut off from the API server did not give up")
	}
	select {
	case err := <-twoLeads:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * one.duration):
		t.Fatal("the standby did not take the lease that ran out")
	}
	if took := time.Now(); !took.After(gaveUp) {
		t.Errorf("the standby took the lease at %v, before the leader gave up at %v", took, gaveUp)
	}
	if err := one.Release(ctx); err != nil { // lost: nothing to hand on, and the lease stays b's
		t.Fatal(err)
	}
	time.Sleep(5 * two.retry)
	select {
	case <-two.Lost():
		t.Fatal("the new leader lost the lease after the old one released it")
	default:
	}
}

func TestStandbyWaitsForTheLeaseToRunOut(t *testing.T) {
	server := newFakeAPI(t)
	one, two := newReplica(server, "pod-1"), newReplica(server, "pod-2")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := one.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	// The leader dies: it neither renews the lease nor hands it on.
	one.stop()
	<-one.renewing
	began := time.Now()
	if err := two.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(began); waited < two.duration {
		t.Errorf("the standby took one lease nobody renews after %v, before it ran out (%v)", waited, two.duration)
	}
}

func TestRestartedLeaderTakesItsLeaseAtOnce(t *testing.T) {
	server := newFakeAPI(t)
	one := newReplica(server, "pod-1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := one.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	one.stop()
	<-one.renewing
	// The container of the pod starts again: the same name, one new process.
	again := newReplica(server, "pod-1")
	began := time.Now()
	if err := again.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(began); waited > again.duration/2 {
		t.Errorf("the pod that held the lease waited %v to take it again", waited)
	}
}

func TestOfTwoStandbysOneTakesTheLease(t *testing.T) {
	server := newFakeAPI(t)
	one := newReplica(server, "pod-1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := one.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	two, three := newReplica(server, "pod-2"), newReplica(server, "pod-3")
	twoLeads, threeLeads := acquire(ctx, two), acquire(ctx, three)
	time.Sleep(5 * one.retry)
	if err := one.Release(ctx); err != nil {
		t.Fatal(err)
	}
	var first replica
	select {
	case err := <-twoLeads:
		first = two
		requireNoError(t, err)
	case err := <-threeLeads:
		first = three
		requireNoError(t, err)
	case <-time.After(one.duration):
		t.Fatal("neither standby took the lease that was handed on")
	}
	select {
	case err := <-twoLeads:
		t.Fatalf("both standbys lead (%v)", err)
	case err := <-threeLeads:
		t.Fatalf("both standbys lead (%v)", err)
	case <-time.After(3 * one.duration):
	}
	if err := first.Release(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestAnnouncePointsTheServiceAtTheLeader(t *testing.T) {
	server := newFakeAPI(t)
	one, two := newReplica(server, "pod-1"), newReplica(server, "pod-2")
	ctx := context.Background()
	slice := func() map[string]any {
		t.Helper()
		resp, err := http.Get(server.URL + "/apis/discovery.k8s.io/v1/namespaces/camus/endpointslices/camus-editorial")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var object map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&object); err != nil {
			t.Fatal(err)
		}
		return object
	}
	if err := one.Announce(ctx); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(slice())
	for _, want := range []string{
		`"kubernetes.io/service-name":"camus-editorial"`, `"endpointslice.kubernetes.io/managed-by":"camus"`,
		`"addressType":"IPv4"`, `"addresses":["10.42.0.1"]`, `"ready":true`, `"name":"pod-1"`,
		`"ports":[{"port":8080,"protocol":"TCP"}]`,
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("the EndpointSlice lacks %s: %s", want, data)
		}
	}
	if err := two.Announce(ctx); err != nil { // the next leader writes it over
		t.Fatal(err)
	}
	data, _ = json.Marshal(slice())
	if !strings.Contains(string(data), `"addresses":["10.42.0.2"]`) || strings.Contains(string(data), "10.42.0.1") {
		t.Errorf("the EndpointSlice does not lead to the new leader alone: %s", data)
	}
}

func TestAFrozenLeaderIsNoLongerValid(t *testing.T) {
	server := newFakeAPI(t)
	one := newReplica(server, "pod-1")
	if one.Valid() {
		t.Fatal("a standby counts as one valid leader")
	}
	if err := one.Acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * one.deadline) // renewing all the while
	if !one.Valid() {
		t.Fatal("the leader that renews its lease is not valid")
	}
	// Frozen: nothing runs, not even the renewing, which would give up only once it runs again.
	one.stop()
	<-one.renewing
	time.Sleep(one.deadline)
	if one.Valid() {
		t.Error("a leader that has not renewed its lease for the deadline is still valid")
	}
}

func requireNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
