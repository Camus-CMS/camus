package visitor

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
)

// FormEntry is what a visitor sent with a form page (see formpage.go): the value of each of its fields by the label the
// field had, in the order of the form, and until when it is kept.
type FormEntry struct {
	ID     string      `json:"id"`
	At     time.Time   `json:"at"`
	Until  time.Time   `json:"until"`          // it is deleted then (the field keep of the page)
	Page   string      `json:"page"`           // the public address of the form page
	Lang   string      `json:"lang,omitempty"` // the language of the page
	Fields []FormValue `json:"fields"`
	// Confirmed is when the address of the entry confirmed it, on a form page that asks for it (its field confirm).
	Confirmed time.Time `json:"confirmed,omitzero"`
	// Email is the address the link to confirm the entry went to, while it waits for that (see Entries.AddPending).
	Email string `json:"email,omitempty"`
}

// FormEvent is an entry of a form page whose entries go to the plugins (its field to_plugins), kept until the editorial
// server hands it to them (see Entries.AddFormEvent).
type FormEvent struct {
	Title string    `json:"title"`          // of the form page
	Link  string    `json:"link,omitempty"` // the whole address of the form page, where the site has one
	Added time.Time `json:"added"`          // when it was kept: one not handed on within a day goes
	Entry FormEntry `json:"entry"`
}

// formEventTTL is how long an entry waits to be handed to the plugins at most.
const formEventTTL = 24 * time.Hour

// FormValue is a field of an entry: its label, and what was sent in it (the options chosen, separated by commas; the
// names of the files sent, and the files).
type FormValue struct {
	Label string      `json:"label"`
	Value string      `json:"value"`
	Files []EntryFile `json:"files,omitempty"`
}

// EntryFile is a file sent in a field of an entry: its number in the entry, by which it is kept (see Entries.PutFile),
// and its name as it was sent, its type and its size in bytes.
type EntryFile struct {
	N    int    `json:"n"`
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// FormInfo is what is known of a form page that has entries: its address and its title at its last entry, and how many
// entries it has now and when the last one came (Forms counts them).
type FormInfo struct {
	Page    string    `json:"page"`
	Title   string    `json:"title,omitempty"`
	Entries int       `json:"entries"`
	Last    time.Time `json:"last,omitzero"`
}

// ErrFull says that a form page takes no more entries: it has as many as its limit (see Entries.AddEntry).
var ErrFull = errors.New("the form takes no more entries")

// Entries keeps what visitors sent with the form pages of each site, each entry until its time.
type Entries interface {
	// AddEntry keeps an entry of a form page whose title is title; it takes the entries of the page whose time is over
	// away. With a limit above 0 it keeps it only while the page has fewer entries (ErrFull), also against the servers
	// that add one at the same moment.
	AddEntry(ctx context.Context, site, title string, entry FormEntry, limit int) error
	// EntryCount is how many entries a form page has, without reading them: those whose time is over count until they
	// are taken away (see FormEntries).
	EntryCount(ctx context.Context, site, page string) (int, error)
	// AddPending keeps an entry that waits for its address to confirm it, until its time (Until); it is no entry of
	// the page, and AddEntry with the same entry makes it one.
	AddPending(ctx context.Context, site string, entry FormEntry) error
	// Pending is the entry of a form page that waits for its address: ErrNotFound where it is not there, or its time
	// is over.
	Pending(ctx context.Context, site, page, id string) (FormEntry, error)
	// DeletePending deletes the entry of a form page that waited for its address; one that is not there is fine.
	DeletePending(ctx context.Context, site, page, id string) error
	// HasEntry says whether a form page has the entry id.
	HasEntry(ctx context.Context, site, page, id string) (bool, error)
	// AddFormEvent keeps an entry for the plugins until the editorial server takes it (see FormEvents and
	// DeleteFormEvent).
	AddFormEvent(ctx context.Context, site string, event FormEvent) error
	// FormEvents are the entries of the forms of a site for the plugins, the oldest first; those that waited a day are
	// taken away.
	FormEvents(ctx context.Context, site string) ([]FormEvent, error)
	// DeleteFormEvent takes the entry id away from those for the plugins; one that is not there is fine.
	DeleteFormEvent(ctx context.Context, site, id string) error
	// Forms are the form pages of a site that have entries, sorted by their address.
	Forms(ctx context.Context, site string) ([]FormInfo, error)
	// FormEntries are the entries of a form page, the newest first; those whose time is over are taken away.
	FormEntries(ctx context.Context, site, page string) ([]FormEntry, error)
	// PutFile keeps the file number n of the entry id of a form page, before the entry (or the one that waits for its
	// address) names it; it goes with the entry. File reads it (ErrNotFound: it is not there); DeleteFiles takes the
	// files of an entry that was not kept away.
	PutFile(ctx context.Context, site, page, id string, n int, data []byte) error
	File(ctx context.Context, site, page, id string, n int) ([]byte, error)
	DeleteFiles(ctx context.Context, site, page, id string) error
	// DeleteEntry takes an entry away, with its files (false: it was not there); DeleteEntries all of a form page.
	DeleteEntry(ctx context.Context, site, page, id string) (bool, error)
	DeleteEntries(ctx context.Context, site, page string) error
	// Expire takes away every entry of every site whose time is over, and says how many.
	Expire(ctx context.Context) (int, error)
}

// The entries lie beside the accounts: sites/<site>/forms/<key>/ for each form page, with form.json (its FormInfo, as
// of its last entry), entries/<id>.json for each entry and files/<id>/<n> for its files; the key is a hash of the
// address of the page, the ID the time of the entry and a random part, so that the names sort by time.

// entryID is what the ID of an entry looks like.
var entryID = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}$`)

func newEntryID(at time.Time) string {
	random := make([]byte, 4)
	if _, err := rand.Read(random); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return at.UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(random)
}

func (s *ObjectStore) formDir(site, page string) (string, error) {
	dir, err := s.siteDir(site)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(page, "/") {
		return "", fmt.Errorf("%w: form %q", ErrInvalid, page)
	}
	return dir + "/forms/" + hashOf(page, 16), nil
}

// AddEntry writes the entry and form.json of its page; with a limit, under the lock of the page, once it counted the
// entries there are.
func (s *ObjectStore) AddEntry(ctx context.Context, site, title string, entry FormEntry, limit int) error {
	dir, err := s.formDir(site, entry.Page)
	if err != nil {
		return err
	}
	if !entryID.MatchString(entry.ID) {
		return fmt.Errorf("%w: entry %q", ErrInvalid, entry.ID)
	}
	data, err := encode(entry)
	if err != nil {
		return err
	}
	if limit > 0 {
		unlock, err := s.bucket.Lock(ctx, dir+"/entries")
		if err != nil {
			return err
		}
		defer unlock()
		entries, err := s.readEntries(ctx, dir)
		if err != nil {
			return err
		}
		if len(entries) >= limit {
			return ErrFull
		}
	}
	if err := s.bucket.Create(ctx, dir+"/entries/"+entry.ID+".json", data); errors.Is(err, objectstore.ErrExists) {
		return ErrExists // taken before: an entry confirmed twice at the same moment, say
	} else if err != nil {
		return err
	}
	if err := s.write(ctx, dir+"/form.json", FormInfo{Page: entry.Page, Title: title, Last: entry.At}); err != nil {
		return err
	}
	_, err = s.readEntries(ctx, dir)
	return err
}

// AddPending writes the entry to pending/ of its page.
func (s *ObjectStore) AddPending(ctx context.Context, site string, entry FormEntry) error {
	dir, err := s.formDir(site, entry.Page)
	if err != nil {
		return err
	}
	if !entryID.MatchString(entry.ID) {
		return fmt.Errorf("%w: entry %q", ErrInvalid, entry.ID)
	}
	data, err := encode(entry)
	if err != nil {
		return err
	}
	return s.bucket.Create(ctx, dir+"/pending/"+entry.ID+".json", data)
}

// Pending reads the entry in pending/; one whose time is over it deletes.
func (s *ObjectStore) Pending(ctx context.Context, site, page, id string) (FormEntry, error) {
	var entry FormEntry
	dir, err := s.formDir(site, page)
	if err != nil {
		return entry, err
	}
	if !entryID.MatchString(id) {
		return entry, ErrNotFound
	}
	key := dir + "/pending/" + id + ".json"
	if _, err := s.readJSON(ctx, key, &entry); err != nil {
		return entry, err
	}
	if !entry.Until.IsZero() && !s.Now().Before(entry.Until) {
		return FormEntry{}, errors.Join(ErrNotFound, s.bucket.Delete(ctx, key))
	}
	return entry, nil
}

// DeletePending deletes the object of the entry in pending/.
func (s *ObjectStore) DeletePending(ctx context.Context, site, page, id string) error {
	dir, err := s.formDir(site, page)
	if err != nil || !entryID.MatchString(id) {
		return err
	}
	return s.bucket.Delete(ctx, dir+"/pending/"+id+".json")
}

// HasEntry looks for the object of the entry.
func (s *ObjectStore) HasEntry(ctx context.Context, site, page, id string) (bool, error) {
	dir, err := s.formDir(site, page)
	if err != nil || !entryID.MatchString(id) {
		return false, err
	}
	_, err = s.bucket.Get(ctx, dir+"/entries/"+id+".json")
	if errors.Is(err, objectstore.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// AddFormEvent writes the entry to form-events/ of the site.
func (s *ObjectStore) AddFormEvent(ctx context.Context, site string, event FormEvent) error {
	dir, err := s.siteDir(site)
	if err != nil {
		return err
	}
	if !entryID.MatchString(event.Entry.ID) {
		return fmt.Errorf("%w: entry %q", ErrInvalid, event.Entry.ID)
	}
	data, err := encode(event)
	if err != nil {
		return err
	}
	return s.bucket.Put(ctx, dir+"/form-events/"+event.Entry.ID+".json", data)
}

// FormEvents reads form-events/ of the site.
func (s *ObjectStore) FormEvents(ctx context.Context, site string) ([]FormEvent, error) {
	dir, err := s.siteDir(site)
	if err != nil {
		return nil, err
	}
	return s.readEvents(ctx, dir+"/form-events")
}

// readEvents reads the entries for the plugins in folder, the oldest first, and takes away those that waited a day.
func (s *ObjectStore) readEvents(ctx context.Context, folder string) ([]FormEvent, error) {
	listed, err := s.bucket.List(ctx, folder)
	if err != nil {
		return nil, err
	}
	var events []FormEvent
	for _, item := range listed {
		if item.Dir || !strings.HasSuffix(item.Name, ".json") {
			continue
		}
		key := folder + "/" + item.Name
		var event FormEvent
		if _, err := s.readJSON(ctx, key, &event); errors.Is(err, ErrNotFound) {
			continue // taken meanwhile
		} else if err != nil {
			return nil, err
		}
		if !s.Now().Before(event.Added.Add(formEventTTL)) {
			if err := s.bucket.Delete(ctx, key); err != nil {
				return nil, err
			}
			continue
		}
		events = append(events, event)
	}
	slices.SortFunc(events, func(a, b FormEvent) int { return strings.Compare(a.Entry.ID, b.Entry.ID) })
	return events, nil
}

// DeleteFormEvent deletes the object in form-events/.
func (s *ObjectStore) DeleteFormEvent(ctx context.Context, site, id string) error {
	dir, err := s.siteDir(site)
	if err != nil || !entryID.MatchString(id) {
		return err
	}
	return s.bucket.Delete(ctx, dir+"/form-events/"+id+".json")
}

// EntryCount counts the entries of the page by their names.
func (s *ObjectStore) EntryCount(ctx context.Context, site, page string) (int, error) {
	dir, err := s.formDir(site, page)
	if err != nil {
		return 0, err
	}
	listed, err := s.bucket.List(ctx, dir+"/entries")
	if errors.Is(err, ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	count := 0
	for _, item := range listed {
		if !item.Dir && strings.HasSuffix(item.Name, ".json") {
			count++
		}
	}
	return count, nil
}

// readEntries reads the entries of a form page, the newest first, and takes away those whose time is over.
func (s *ObjectStore) readEntries(ctx context.Context, dir string) ([]FormEntry, error) {
	return s.readIn(ctx, dir+"/entries")
}

// readIn reads the entries in folder (entries/ or pending/ of a form page), the newest first, and takes away those
// whose time is over.
func (s *ObjectStore) readIn(ctx context.Context, folder string) ([]FormEntry, error) {
	listed, err := s.bucket.List(ctx, folder)
	if err != nil {
		return nil, err
	}
	now := s.Now()
	var entries []FormEntry
	for _, item := range listed {
		if item.Dir || !strings.HasSuffix(item.Name, ".json") {
			continue
		}
		key := folder + "/" + item.Name
		var entry FormEntry
		if _, err := s.readJSON(ctx, key, &entry); errors.Is(err, ErrNotFound) {
			continue // taken away meanwhile
		} else if err != nil {
			return nil, err
		}
		if !entry.Until.IsZero() && !now.Before(entry.Until) {
			if err := s.expired(ctx, folder, entry.ID, key); err != nil {
				return nil, err
			}
			continue
		}
		entries = append(entries, entry)
	}
	slices.SortFunc(entries, func(a, b FormEntry) int { return strings.Compare(b.ID, a.ID) })
	return entries, nil
}

// expired deletes the object key of an entry in folder whose time is over, and its files: those of an entry that
// waited for its address only where it is no entry now (confirmed, its files are those of the entry).
func (s *ObjectStore) expired(ctx context.Context, folder, id, key string) error {
	formDir := path.Dir(folder)
	if path.Base(folder) == "pending" {
		_, err := s.bucket.Get(ctx, formDir+"/entries/"+id+".json")
		if err == nil {
			return s.bucket.Delete(ctx, key)
		}
		if !errors.Is(err, objectstore.ErrNotFound) {
			return err
		}
	}
	if err := s.bucket.DeleteAll(ctx, formDir+"/files/"+id); err != nil {
		return err
	}
	return s.bucket.Delete(ctx, key)
}

// strayFiles deletes the files of formDir whose entry is not there, a day after it came: an entry that was not kept
// after its files were (the server stopped in between).
func (s *ObjectStore) strayFiles(ctx context.Context, formDir string) (int, error) {
	listed, err := s.bucket.List(ctx, formDir+"/files")
	if err != nil {
		return 0, err
	}
	gone := 0
	for _, item := range listed {
		at, err := time.Parse("20060102T150405Z", strings.SplitN(item.Name, "-", 2)[0])
		if !item.Dir || !entryID.MatchString(item.Name) || err != nil || s.Now().Before(at.Add(pendingTTL+time.Hour)) {
			continue
		}
		there := false
		for _, folder := range []string{"entries", "pending"} {
			_, err := s.bucket.Get(ctx, formDir+"/"+folder+"/"+item.Name+".json")
			if err == nil {
				there = true
			} else if !errors.Is(err, objectstore.ErrNotFound) {
				return gone, err
			}
		}
		if !there {
			if err := s.bucket.DeleteAll(ctx, formDir+"/files/"+item.Name); err != nil {
				return gone, err
			}
			gone++
		}
	}
	return gone, nil
}

// Forms reads form.json of every form page of the site and counts its entries.
func (s *ObjectStore) Forms(ctx context.Context, site string) ([]FormInfo, error) {
	dir, err := s.siteDir(site)
	if err != nil {
		return nil, err
	}
	listed, err := s.bucket.List(ctx, dir+"/forms")
	if err != nil {
		return nil, err
	}
	var forms []FormInfo
	for _, item := range listed {
		if !item.Dir {
			continue
		}
		formDir := dir + "/forms/" + item.Name
		var info FormInfo
		if _, err := s.readJSON(ctx, formDir+"/form.json", &info); errors.Is(err, ErrNotFound) {
			continue
		} else if err != nil {
			return nil, err
		}
		entries, err := s.readEntries(ctx, formDir)
		if err != nil {
			return nil, err
		}
		if len(entries) == 0 {
			continue
		}
		info.Entries, info.Last = len(entries), entries[0].At
		forms = append(forms, info)
	}
	slices.SortFunc(forms, func(a, b FormInfo) int { return strings.Compare(a.Page, b.Page) })
	return forms, nil
}

// FormEntries reads the entries of a form page.
func (s *ObjectStore) FormEntries(ctx context.Context, site, page string) ([]FormEntry, error) {
	dir, err := s.formDir(site, page)
	if err != nil {
		return nil, err
	}
	return s.readEntries(ctx, dir)
}

// PutFile writes files/<id>/<n> of the page.
func (s *ObjectStore) PutFile(ctx context.Context, site, page, id string, number int, data []byte) error {
	dir, err := s.formDir(site, page)
	if err != nil {
		return err
	}
	if !entryID.MatchString(id) || number < 0 {
		return fmt.Errorf("%w: file %q %d", ErrInvalid, id, number)
	}
	return s.bucket.Put(ctx, dir+"/files/"+id+"/"+strconv.Itoa(number), data)
}

// File reads files/<id>/<n> of the page.
func (s *ObjectStore) File(ctx context.Context, site, page, id string, number int) ([]byte, error) {
	dir, err := s.formDir(site, page)
	if err != nil {
		return nil, err
	}
	if !entryID.MatchString(id) || number < 0 {
		return nil, ErrNotFound
	}
	read, err := s.bucket.Get(ctx, dir+"/files/"+id+"/"+strconv.Itoa(number))
	if errors.Is(err, objectstore.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return read.Data, nil
}

// DeleteFiles deletes files/<id>/ of the page.
func (s *ObjectStore) DeleteFiles(ctx context.Context, site, page, id string) error {
	dir, err := s.formDir(site, page)
	if err != nil || !entryID.MatchString(id) {
		return err
	}
	return s.bucket.DeleteAll(ctx, dir+"/files/"+id)
}

// DeleteEntry deletes the object of an entry, and its files.
func (s *ObjectStore) DeleteEntry(ctx context.Context, site, page, id string) (bool, error) {
	dir, err := s.formDir(site, page)
	if err != nil {
		return false, err
	}
	if !entryID.MatchString(id) {
		return false, nil
	}
	key := dir + "/entries/" + id + ".json"
	if _, err := s.bucket.Get(ctx, key); err != nil {
		if errors.Is(err, objectstore.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, errors.Join(s.bucket.Delete(ctx, key), s.bucket.DeleteAll(ctx, dir+"/files/"+id))
}

// DeleteEntries deletes everything of a form page.
func (s *ObjectStore) DeleteEntries(ctx context.Context, site, page string) error {
	dir, err := s.formDir(site, page)
	if err != nil {
		return err
	}
	return s.bucket.DeleteAll(ctx, dir)
}

// Expire reads the entries of every form page of every site, those that wait for their address and those for the
// plugins, which takes away those whose time is over, and the files left without an entry.
func (s *ObjectStore) Expire(ctx context.Context) (int, error) {
	sites, err := s.bucket.List(ctx, "sites")
	if err != nil {
		return 0, err
	}
	gone := 0
	for _, site := range sites {
		if !site.Dir {
			continue
		}
		waiting, err := s.bucket.List(ctx, "sites/"+site.Name+"/form-events")
		if err != nil {
			return gone, err
		}
		if len(waiting) > 0 {
			kept, err := s.readEvents(ctx, "sites/"+site.Name+"/form-events")
			if err != nil {
				return gone, err
			}
			gone += max(0, len(waiting)-len(kept))
		}
		forms, err := s.bucket.List(ctx, "sites/"+site.Name+"/forms")
		if err != nil {
			return gone, err
		}
		for _, form := range forms {
			if !form.Dir {
				continue
			}
			for _, folder := range []string{"entries", "pending"} {
				folder = "sites/" + site.Name + "/forms/" + form.Name + "/" + folder
				before, err := s.bucket.List(ctx, folder)
				if err != nil {
					return gone, err
				}
				after, err := s.readIn(ctx, folder)
				if err != nil {
					return gone, err
				}
				gone += max(0, len(before)-len(after))
			}
			stray, err := s.strayFiles(ctx, "sites/"+site.Name+"/forms/"+form.Name)
			if err != nil {
				return gone, err
			}
			gone += stray
		}
	}
	return gone, nil
}
