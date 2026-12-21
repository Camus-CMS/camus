package visitor

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
)

// Subscriber is an address that subscribed to an overview, with the moment it confirmed the subscription: its consent.
type Subscriber struct {
	Email       string    `json:"email"`
	Name        string    `json:"name,omitempty"`
	ConfirmedAt time.Time `json:"confirmed_at"`
	// Weekly: it gets the new entries once a week (see announce.go), not soon after they appear.
	Weekly bool `json:"weekly,omitempty"`
}

// ListState is what the server knows of an overview that has subscribers (see announce.go).
type ListState struct {
	Path  string `json:"path"`            // the address of the overview on its site ("/programm")
	Title string `json:"title,omitempty"` // as its feed names it, at the last look
	// Offered: the overview offered the subscription at the last look; false: it is gone or offers none any more.
	Offered bool `json:"offered"`
	// Started: the entries of the overview were taken in once, all of them as announced, when it began to offer the
	// subscription (or got its first subscriber); only what comes later is.
	Started bool   `json:"started"`
	Soon    Queue  `json:"soon"`           // for the subscribers who get the new entries soon after they appear
	Weekly  Queue  `json:"weekly"`         // for those who get them once a week
	Sent    []Sent `json:"sent,omitempty"` // the last e-mails, the newest first
}

// Queue is what the announcements of one rhythm know of an overview.
type Queue struct {
	Announced map[string]time.Time `json:"announced,omitempty"` // the ID of an entry → when it was announced
	Waiting   []Waiting            `json:"waiting,omitempty"`   // new entries, gathered for the next e-mail
}

// Waiting is a new entry of an overview, since it was seen first; Failed: why the e-mail of an entry of a newsletter
// could not be made at the last try.
type Waiting struct {
	Entry
	Seen   time.Time `json:"seen"`
	Failed string    `json:"failed,omitempty"`
}

// Sent is an e-mail of new entries: when it went into the outbox, with how many entries, to how many subscribers, and
// whether it was the weekly one; that of a newsletter names its entry (Entry, Title). Once it went to all, Done says
// when, Delivered to how many it went and Refused how many addresses the mail server refused; Dropped: it was not sent
// to all, since it waited too long or its site went.
type Sent struct {
	At         time.Time `json:"at"`
	Entries    int       `json:"entries"`
	Recipients int       `json:"recipients"`
	Weekly     bool      `json:"weekly,omitempty"`
	Entry      string    `json:"entry,omitempty"` // the address of the entry of a newsletter
	Title      string    `json:"title,omitempty"`
	Done       time.Time `json:"done,omitzero"`
	Delivered  int       `json:"delivered,omitempty"`
	Refused    int       `json:"refused,omitempty"`
	Dropped    bool      `json:"dropped,omitempty"`
}

// Subscriptions keeps the subscribers of the overviews of each site, what the announcements know of each overview,
// and the outbox of the announcements.
type Subscriptions interface {
	// AddSubscriber adds an address to an overview (false: it was there already, and stays as it was but for the
	// rhythm, which it takes from subscriber).
	AddSubscriber(ctx context.Context, site, list string, subscriber Subscriber) (bool, error)
	// RemoveSubscriber takes an address off an overview (false: it was not there).
	RemoveSubscriber(ctx context.Context, site, list, email string) (bool, error)
	// Subscriber is the subscription of an address to an overview (ErrNotFound: it has none).
	Subscriber(ctx context.Context, site, list, email string) (*Subscriber, error)
	Subscribers(ctx context.Context, site, list string) ([]Subscriber, error)
	// Lists are the overviews of a site that have had subscribers or offered the subscription (Announcer.Overviews).
	Lists(ctx context.Context, site string) ([]*ListState, error)
	// UpdateList changes what is known of an overview under a lock; an overview not known yet begins with it.
	UpdateList(ctx context.Context, site, list string, change func(state *ListState) error) (*ListState, error)
	// Queue puts an announcement into the outbox; Queued names those in it, the oldest first.
	Queue(ctx context.Context, item *Announcement) error
	Queued(ctx context.Context) ([]string, error)
	ReadQueued(ctx context.Context, name string) (*Announcement, error)
	// WriteQueued keeps how far the sending got; Done takes the announcement out of the outbox.
	WriteQueued(ctx context.Context, name string, item *Announcement) error
	Done(ctx context.Context, name string) error
}

// The subscriptions lie beside the accounts: sites/<site>/lists/<key>/ for each overview, with list.json (its
// ListState) and subscribers/<hash of the address>.json for each address that confirmed; the key is a hash of the
// address of the overview. outbox/ holds the announcements still to be sent.

func hashOf(text string, length int) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])[:length]
}

func (s *ObjectStore) listDir(site, list string) (string, error) {
	dir, err := s.siteDir(site)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(list, "/") {
		return "", fmt.Errorf("%w: list %q", ErrInvalid, list)
	}
	return dir + "/lists/" + hashOf(list, 16), nil
}

func (s *ObjectStore) subscriberKey(site, list, email string) (string, error) {
	dir, err := s.listDir(site, list)
	if err != nil {
		return "", err
	}
	return dir + "/subscribers/" + hashOf(NormalizeEmail(email), 32) + ".json", nil
}

// AddSubscriber creates the object of the address; one made at the same time by another server wins. One that is there
// keeps its moment of consent and takes the rhythm.
func (s *ObjectStore) AddSubscriber(ctx context.Context, site, list string, subscriber Subscriber) (bool, error) {
	subscriber.Email = NormalizeEmail(subscriber.Email)
	if !validEmail(subscriber.Email) {
		return false, fmt.Errorf("%w: %q is no e-mail address", ErrInvalid, subscriber.Email)
	}
	key, err := s.subscriberKey(site, list, subscriber.Email)
	if err != nil {
		return false, err
	}
	if err := s.ensureList(ctx, site, list); err != nil {
		return false, err
	}
	data, err := encode(subscriber)
	if err != nil {
		return false, err
	}
	// created only where there is none, so the first subscription stays with its moment of consent
	if err := s.bucket.Create(ctx, key, data); errors.Is(err, objectstore.ErrExists) {
		var there Subscriber
		if _, err := s.readJSON(ctx, key, &there); err != nil {
			return false, err
		}
		if there.Weekly != subscriber.Weekly {
			there.Weekly = subscriber.Weekly
			return false, s.write(ctx, key, &there)
		}
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, nil
}

// ensureList creates list.json of an overview when it has none yet: the announcements begin with it (see
// ListState.Started).
func (s *ObjectStore) ensureList(ctx context.Context, site, list string) error {
	dir, err := s.listDir(site, list)
	if err != nil {
		return err
	}
	data, err := encode(&ListState{Path: list, Offered: true})
	if err != nil {
		return err
	}
	if err := s.bucket.Create(ctx, dir+"/list.json", data); err != nil && !errors.Is(err, objectstore.ErrExists) {
		return err
	}
	return nil
}

// RemoveSubscriber removes the object of the address.
func (s *ObjectStore) RemoveSubscriber(ctx context.Context, site, list, email string) (bool, error) {
	key, err := s.subscriberKey(site, list, email)
	if err != nil {
		return false, err
	}
	if _, err := s.bucket.Get(ctx, key); errors.Is(err, objectstore.ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, s.bucket.Delete(ctx, key)
}

// Subscriber reads the object of the address.
func (s *ObjectStore) Subscriber(ctx context.Context, site, list, email string) (*Subscriber, error) {
	key, err := s.subscriberKey(site, list, email)
	if err != nil {
		return nil, err
	}
	var subscriber Subscriber
	if _, err := s.readJSON(ctx, key, &subscriber); err != nil {
		return nil, err
	}
	return &subscriber, nil
}

// Subscribers are the addresses of an overview, sorted.
func (s *ObjectStore) Subscribers(ctx context.Context, site, list string) ([]Subscriber, error) {
	dir, err := s.listDir(site, list)
	if err != nil {
		return nil, err
	}
	entries, err := s.bucket.List(ctx, dir+"/subscribers")
	if err != nil {
		return nil, err
	}
	subscribers := make([]Subscriber, 0, len(entries))
	for _, entry := range entries {
		if entry.Dir || !strings.HasSuffix(entry.Name, ".json") {
			continue
		}
		var subscriber Subscriber
		if _, err := s.readJSON(ctx, dir+"/subscribers/"+entry.Name, &subscriber); err != nil {
			if errors.Is(err, ErrNotFound) { // removed meanwhile
				continue
			}
			return nil, err
		}
		subscribers = append(subscribers, subscriber)
	}
	slices.SortFunc(subscribers, func(a, b Subscriber) int { return strings.Compare(a.Email, b.Email) })
	return subscribers, nil
}

// Lists reads list.json of every overview of the site, sorted by address.
func (s *ObjectStore) Lists(ctx context.Context, site string) ([]*ListState, error) {
	dir, err := s.siteDir(site)
	if err != nil {
		return nil, err
	}
	entries, err := s.bucket.List(ctx, dir+"/lists")
	if err != nil {
		return nil, err
	}
	var lists []*ListState
	for _, entry := range entries {
		if !entry.Dir {
			continue
		}
		var state ListState
		if _, err := s.readJSON(ctx, dir+"/lists/"+entry.Name+"/list.json", &state); err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return nil, err
		}
		lists = append(lists, &state)
	}
	slices.SortFunc(lists, func(a, b *ListState) int { return strings.Compare(a.Path, b.Path) })
	return lists, nil
}

// UpdateList changes list.json of an overview under its lock, and creates it where the overview has none yet.
func (s *ObjectStore) UpdateList(ctx context.Context, site, list string, change func(state *ListState) error) (
	*ListState, error,
) {
	dir, err := s.listDir(site, list)
	if err != nil {
		return nil, err
	}
	if err := s.ensureList(ctx, site, list); err != nil {
		return nil, err
	}
	key := dir + "/list.json"
	unlock, err := s.lock(ctx, key)
	if err != nil {
		return nil, err
	}
	defer unlock()
	var state ListState
	version, err := s.readJSON(ctx, key, &state)
	if err != nil {
		return nil, err
	}
	if err := change(&state); err != nil {
		return nil, err
	}
	state.Path = list
	if err := s.replace(ctx, key, &state, version); err != nil {
		return nil, err
	}
	return &state, nil
}

const outbox = "outbox"

// queuedName says whether a name is that of an announcement in the outbox (not a lock, no path).
func queuedName(name string) bool {
	return strings.HasSuffix(name, ".json") && !strings.HasPrefix(name, ".") && !strings.ContainsAny(name, `/\`)
}

// Queue writes the announcement into the outbox, under a name that sorts by the time it came.
func (s *ObjectStore) Queue(ctx context.Context, item *Announcement) error {
	random := make([]byte, 4)
	_, _ = rand.Read(random)
	name := s.Now().UTC().Format("20060102T150405.000000000") + "-" + hex.EncodeToString(random) + ".json"
	return s.write(ctx, outbox+"/"+name, item)
}

// Queued names the announcements in the outbox, the oldest first.
func (s *ObjectStore) Queued(ctx context.Context) ([]string, error) {
	entries, err := s.bucket.List(ctx, outbox)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if !entry.Dir && queuedName(entry.Name) {
			names = append(names, entry.Name)
		}
	}
	slices.Sort(names)
	return names, nil
}

// ReadQueued reads an announcement of the outbox.
func (s *ObjectStore) ReadQueued(ctx context.Context, name string) (*Announcement, error) {
	if !queuedName(name) {
		return nil, ErrNotFound
	}
	var item Announcement
	if _, err := s.readJSON(ctx, outbox+"/"+name, &item); err != nil {
		return nil, err
	}
	return &item, nil
}

// WriteQueued writes an announcement of the outbox again.
func (s *ObjectStore) WriteQueued(ctx context.Context, name string, item *Announcement) error {
	if !queuedName(name) {
		return ErrNotFound
	}
	return s.write(ctx, outbox+"/"+name, item)
}

// Done removes an announcement from the outbox.
func (s *ObjectStore) Done(ctx context.Context, name string) error {
	if !queuedName(name) {
		return ErrNotFound
	}
	return s.bucket.Delete(ctx, outbox+"/"+name)
}
