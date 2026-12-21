package admin

import (
	"fmt"
	"testing"
	"time"
)

func TestAWindowNotHeardOfForAWhileCountsAsClosed(t *testing.T) {
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	hub := &presence{nowFor: func() time.Time { return now }}
	page := presenceKey{path: "/sites/demo/a.yaml"}
	hub.beat(page, windowKey{"anna", "a1"}, "Anna", false)
	ben := windowKey{"ben", "b1"}
	if people, _ := hub.others(page, ben); len(people) != 1 || people[0].Name != "Anna" {
		t.Fatalf("Anna is there: %+v", people)
	}
	now = now.Add(presenceTTL + time.Second)
	if people, _ := hub.others(page, ben); len(people) != 0 {
		t.Errorf("a window not heard of for presenceTTL is gone: %+v", people)
	}
	hub.beat(page, ben, "Ben", false) // and the next heartbeat of anybody forgets it
	if hub.count != 1 || hub.users["anna"] != 0 || len(hub.pages[page]) != 1 {
		t.Errorf("forgotten: count %d, users %v, %v", hub.count, hub.users, hub.pages[page])
	}
}

func TestTheWindowsOfOnePersonAreBounded(t *testing.T) {
	hub := &presence{}
	page := presenceKey{path: "/sites/demo/a.yaml"}
	for k := range presencePerUser + 5 {
		hub.beat(page, windowKey{"anna", fmt.Sprint(k)}, "Anna", false)
	}
	if hub.users["anna"] != presencePerUser || hub.count != presencePerUser {
		t.Errorf("at most %d windows of one person: %d (%d in all)", presencePerUser, hub.users["anna"], hub.count)
	}
	hub.beat(page, windowKey{"ben", "b1"}, "Ben", false)
	if people, _ := hub.others(page, windowKey{"carl", "c1"}); len(people) != 2 {
		t.Errorf("Ben is noted all the same: %+v", people)
	}
	hub.leave(page, windowKey{"anna", "0"})
	if hub.users["anna"] != presencePerUser-1 {
		t.Errorf("a window that closes frees its place: %d", hub.users["anna"])
	}
}

func TestOthersListsWhoCameFirstFirstAndChangingInAnyWindow(t *testing.T) {
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	hub := &presence{nowFor: func() time.Time { return now }}
	page := presenceKey{space: "summer", path: "/sites/demo/a.yaml"}
	hub.beat(page, windowKey{"ben", "b1"}, "Ben", false)
	now = now.Add(time.Second)
	hub.beat(page, windowKey{"anna", "a1"}, "Anna", false)
	hub.beat(page, windowKey{"anna", "a2"}, "Anna", true)
	people, elsewhere := hub.others(page, windowKey{"carl", "c1"})
	if len(people) != 2 || people[0].User != "ben" || people[1].User != "anna" || !people[1].Changing || people[0].Changing || elsewhere {
		t.Fatalf("Ben came first, Anna changes the page in one of her windows: %+v %v", people, elsewhere)
	}
	if people, _ := hub.others(presenceKey{path: "/sites/demo/a.yaml"}, windowKey{"carl", "c1"}); len(people) != 0 {
		t.Errorf("the same page in the working tree is another page than in a workspace: %+v", people)
	}
}
