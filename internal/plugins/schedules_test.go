package plugins

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/plugin"
)

func TestTheTimesOfACron(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no zone Europe/Berlin on this system")
	}
	at := func(text string, loc *time.Location) time.Time {
		parsed, err := time.ParseInLocation("2006-01-02 15:04", text, loc)
		if err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	for _, tc := range []struct {
		cron, after, want string
		loc               *time.Location
	}{
		{"30 3 * * *", "2026-12-10 12:00", "2026-12-11 03:30", time.UTC},
		{"30 3 * * *", "2026-12-10 03:29", "2026-12-10 03:30", time.UTC},
		{"*/15 * * * *", "2026-12-10 12:07", "2026-12-10 12:15", time.UTC},
		{"*/15 * * * *", "2026-12-10 23:59", "2026-12-11 00:00", time.UTC},
		{"0 8 * * MON-FRI", "2026-12-11 09:00", "2026-12-14 08:00", time.UTC}, // Friday after eight: Monday
		{"0 8 * * 7", "2026-12-10 09:00", "2026-12-13 08:00", time.UTC},       // 7 is Sunday
		{"0 0 1 * *", "2026-12-10 09:00", "2027-01-01 00:00", time.UTC},
		{"@yearly", "2026-12-10 09:00", "2027-01-01 00:00", time.UTC},
		{"0 12 13 * FRI", "2026-12-10 09:00", "2026-12-11 12:00", time.UTC}, // either day will do
		{"0 9 29 FEB *", "2026-03-01 00:00", "2028-02-29 09:00", time.UTC},
		{"10-20/5 6 * * *", "2026-12-10 06:12", "2026-12-10 06:15", time.UTC},
		{"0 3 * * *", "2026-12-10 12:00", "2026-12-11 03:00", berlin},
		// the night the clocks go forward, 2:30 is not there: the next day's comes
		{"30 2 * * *", "2027-03-28 01:00", "2027-03-29 02:30", berlin},
	} {
		spec, err := parseCron(tc.cron)
		if err != nil {
			t.Fatalf("%s: %v", tc.cron, err)
		}
		got := spec.next(at(tc.after, tc.loc), tc.loc)
		if want := at(tc.want, tc.loc); !got.Equal(want) {
			t.Errorf("%s after %s: %v, want %v", tc.cron, tc.after, got, want)
		}
	}
	for _, wrong := range []string{"", "* * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "*/0 * * * *",
		"5-1 * * * *", "* * * FOO *", "@sometimes"} {
		if _, err := parseCron(wrong); err == nil {
			t.Errorf("%q is read", wrong)
		}
	}
	if err := checkSchedules([]plugin.Schedule{{Name: "never", Cron: "0 0 30 2 *"}}); err == nil ||
		!strings.Contains(err.Error(), "never comes") {
		t.Errorf("the 30th of February: %v", err)
	}
	if err := checkSchedules([]plugin.Schedule{{Name: "a", Cron: "@daily", TimeZone: "Mars/Olympus"}}); err == nil {
		t.Error("a zone nobody knows")
	}
}

// scheduled is a plugin with a schedule every quarter of an hour, which keeps the times it hears of.
type scheduled struct {
	mu    sync.Mutex
	times []plugin.ScheduleEvent
}

func (s *scheduled) heard() []plugin.ScheduleEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]plugin.ScheduleEvent(nil), s.times...)
}

func TestAPluginHearsOfTheTimesOfItsSchedules(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	plug := &scheduled{}
	served := &plugin.Plugin{
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "example.sync", Version: "1.0", Title: "Sync",
			Schedules: []plugin.Schedule{{Name: "quarter", Cron: "*/15 * * * *"}},
		},
		Schedules: map[string]func(context.Context, plugin.ScheduleEvent) error{
			"quarter": func(_ context.Context, due plugin.ScheduleEvent) error {
				plug.mu.Lock()
				defer plug.mu.Unlock()
				plug.times = append(plug.times, due)
				return nil
			},
		},
	}
	server := httptest.NewServer(served.Handler(""))
	defer server.Close()
	files := resource.NewMem(nil)
	newHost := func(rights ...string) *Host {
		host, err := New(map[string]config.Plugin{"sync": {URL: server.URL, Rights: rights}}, files, quiet)
		if err != nil {
			t.Fatal(err)
		}
		host.Ready(ctx, 5*time.Second)
		return host
	}
	releases, err := publish.NewFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	host := newHost(plugin.RightSchedules)
	follower := &Follower{Host: host, Store: releases, Log: quiet}

	// New, the schedule begins with its next time.
	start := time.Date(2025, 6, 2, 12, 7, 0, 0, time.UTC)
	if next := follower.Schedules(ctx, start); !next.Equal(time.Date(2025, 6, 2, 12, 15, 0, 0, time.UTC)) {
		t.Fatalf("the next time: %v", next)
	}
	if waiting, _ := host.Plugin("sync").Counts(); waiting != 0 {
		t.Fatalf("an event at once: %d", waiting)
	}
	// Its time comes.
	follower.Schedules(ctx, start.Add(9*time.Minute))
	// The server was down for an hour: the last time alone, with those it missed.
	follower.Schedules(ctx, start.Add(69*time.Minute))
	if waiting, _ := host.Plugin("sync").Counts(); waiting != 2 {
		t.Fatalf("waiting: %d", waiting)
	}
	go host.Run(ctx)
	eventually(t, "the two times", func() bool { return len(plug.heard()) == 2 })
	got := plug.heard()
	if got[0].Schedule != "quarter" || !got[0].At.Equal(time.Date(2025, 6, 2, 12, 15, 0, 0, time.UTC)) ||
		got[0].Missed != 0 || got[0].Sites == nil {
		t.Fatalf("the first time: %+v", got[0])
	}
	if !got[1].At.Equal(time.Date(2025, 6, 2, 13, 15, 0, 0, time.UTC)) || got[1].Missed != 3 {
		t.Fatalf("after an hour: %+v", got[1])
	}

	// Another server on the same storage knows what came: nothing comes twice.
	again := &Follower{Host: newHost(plugin.RightSchedules), Store: releases, Log: quiet}
	if next := again.Schedules(ctx, start.Add(70*time.Minute)); !next.Equal(
		time.Date(2025, 6, 2, 13, 30, 0, 0, time.UTC)) {
		t.Fatalf("the next time after a restart: %v", next)
	}
	if waiting, _ := again.Host.Plugin("sync").Counts(); waiting != 0 {
		t.Fatalf("again after a restart: %d", waiting)
	}

	// Without the right, no time comes.
	none := &Follower{Host: newHost(), Store: releases, Log: quiet}
	if next := none.Schedules(ctx, start.Add(3*time.Hour)); !next.IsZero() {
		t.Fatalf("without the right: %v", next)
	}
}
