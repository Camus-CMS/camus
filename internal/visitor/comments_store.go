package visitor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
)

// The comments of the visitors (see comments.go) in the store of the visitors, beside the accounts and the entries of
// the forms, apart from the releases. Below sites/<site>/:
//
//	comments/<hash of the page>/page.json        the address and the language of the page
//	comments/<hash of the page>/items/<id>.json  each comment, whatever its state
//	comments/<hash of the page>/shown.json       the comments the page shows, in one object, for the live servers
//	comments/<hash of the page>/pending/<id>.json a comment of a guest that waits for its address to confirm it
//	comments-waiting/<hash>.<id>                  a comment that waits for the people who moderate
//	comments-refused/<hash>.<id>                  a refused comment, until it goes
//	comments-events/<hash>.<id>                   a new comment the editorial server has yet to tell of
//	comments-reported/<hash>.<id>                 a comment with reports nobody decided about yet
//	comments-reports/<hash>.<id>                  a comment with reports the editorial server has yet to tell of
//	comments-writers/<hash of the writer>         a writer with an approved comment (the mode first)
//	comments-blocked.json                         the block list of the site
//
// shown.json is written under the lock of the page by whoever changes what it shows, so that a live server reads one
// object for a page. The markers let the editorial server list the comments that wait, were refused or reported, and
// the new ones, without reading every comment. A comment that changes after it was kept (a report, a decision, the
// answer of the AI check) changes under a lock of its own (UpdateComment), so that two changes at once lose neither.

// Comment is a comment of a visitor below a page, or a reply of the editorial team.
type Comment struct {
	ID     string    `json:"id"`
	Page   string    `json:"page"` // the public address of the page
	Lang   string    `json:"lang,omitempty"`
	Parent string    `json:"parent,omitempty"` // the comment it answers: replies go one level deep
	At     time.Time `json:"at"`
	Name   string    `json:"name"`
	Text   string    `json:"text"`
	// Account is the account of the visitor who wrote it, Email the confirmed address of a guest; Site the editor who
	// wrote it as the site (the mark of the editorial team).
	Account string `json:"account,omitempty"`
	Email   string `json:"email,omitempty"`
	Site    string `json:"site,omitempty"`
	State   string `json:"state"`            // CommentWaiting, CommentShown or CommentRefused
	Reason  string `json:"reason,omitempty"` // refused: ReasonSpam or ReasonRules
	// DecidedBy and DecidedAt: who approved or refused it last, and when.
	DecidedBy string    `json:"decided_by,omitempty"`
	DecidedAt time.Time `json:"decided_at,omitzero"`
	// Until is when it goes: a refused comment, one that waits for its address.
	Until time.Time `json:"until,omitzero"`
	// Deleted: it was deleted while replies stood below it, which stay; its name and text are gone.
	Deleted bool `json:"deleted,omitempty"`
	// Answers is the reply it answers, where it answers a reply: it lies below the same comment (Parent), and the
	// writer of that reply hears of it.
	Answers string `json:"answers,omitempty"`
	// Notify: its writer hears of the replies to it by e-mail (see replyMail); Mailed: the writer of the comment it
	// answers heard of it, once.
	Notify bool `json:"notify,omitempty"`
	Mailed bool `json:"mailed,omitempty"`
	// Reports are those of the visitors about it that nobody decided about yet (see reportComment); a decision of a
	// moderator ends them.
	Reports []CommentReport `json:"reports,omitempty"`
	// Check is what the AI service answered about it (see CommentCheck); nil: it was not asked.
	Check *CommentCheck `json:"check,omitempty"`
	// Verdicts are what the plugins that hear of the comments of the site answered about it, each once (see
	// Service.ApplyVerdict).
	Verdicts []PluginVerdict `json:"verdicts,omitempty"`
}

// PluginVerdict is what a plugin answered about a new comment (see plugin.EventReply).
type PluginVerdict struct {
	Plugin  string    `json:"plugin"`
	Verdict string    `json:"verdict"` // CheckSpam or CheckFits
	Why     string    `json:"why,omitempty"`
	At      time.Time `json:"at"`
}

// CommentReport is the report of a visitor about a comment that shows: why, in a reason and a few words of their own.
type CommentReport struct {
	At     time.Time `json:"at"`
	Reason string    `json:"reason"` // ReportSpam, ReportRules or ReportUnlawful
	Text   string    `json:"text,omitempty"`
	// By tells two reporters apart, and nothing more: a keyed hash of who reported it (their account, their address
	// or their network address) and of the comment, so that the same visitor reports a comment once and their reports
	// of two comments cannot be put together.
	By string `json:"by"`
}

// CommentCheck is what the AI service answered about a comment (see Service.ApplyCheck).
type CommentCheck struct {
	Verdict string    `json:"verdict"`       // CheckFits, CheckRules or CheckSpam; CheckFailed: no answer
	Why     string    `json:"why,omitempty"` // a sentence of the model
	Model   string    `json:"model,omitempty"`
	At      time.Time `json:"at"`
}

// ErrInvalidComment: a comment, a reply or a writer on the block list is not what it has to be.
var ErrInvalidComment = errors.New("invalid comment")

// ErrUnchanged: the change of UpdateComment leaves the comment as it is.
var ErrUnchanged = errors.New("the comment stays as it is")

// The states of a comment, and why one was refused.
const (
	CommentWaiting = "waiting"
	CommentShown   = "shown"
	CommentRefused = "refused"
	ReasonSpam     = "spam"
	ReasonRules    = "rules"
	// CommentReported lists the comments with reports nobody decided about yet, whatever their state.
	CommentReported = "reported"
)

// Why a visitor reports a comment (CommentReport.Reason): it is spam, it breaks the house rules, or it is unlawful.
const (
	ReportSpam     = "spam"
	ReportRules    = "rules"
	ReportUnlawful = "unlawful"
)

// What the AI service answers about a comment (CommentCheck.Verdict): it fits, it breaks the house rules, it is
// spam; or it gave no answer that is of use.
const (
	CheckFits   = "fits"
	CheckRules  = "rules"
	CheckSpam   = "spam"
	CheckFailed = "failed"
)

// commentMarkers are the folders of the markers of a comment beside its page (see the top), with whether a comment
// has the marker there; the events of the new comments and the reports are put and taken away by themselves.
var commentMarkers = []struct {
	folder string
	has    func(Comment) bool
}{
	{"comments-waiting", func(c Comment) bool { return c.State == CommentWaiting }},
	{"comments-refused", func(c Comment) bool { return c.State == CommentRefused }},
	{"comments-reported", func(c Comment) bool { return len(c.Reports) > 0 }},
}

// commentFolders are every folder of markers of the comments of a site.
var commentFolders = []string{
	"comments-waiting", "comments-refused", "comments-reported", "comments-events", "comments-reports",
}

// Writer is who wrote the comment, as the block list and the mode first know them: "account:<id>" or
// "email:<address>"; "" for a reply of the site.
func (c Comment) Writer() string {
	switch {
	case c.Account != "":
		return "account:" + c.Account
	case c.Email != "":
		return "email:" + NormalizeEmail(c.Email)
	}
	return ""
}

// BlockedWriter is a writer on the block list of a site: their comments are refused at once.
type BlockedWriter struct {
	Writer string    `json:"writer"` // see Comment.Writer
	Name   string    `json:"name,omitempty"`
	By     string    `json:"by,omitempty"`
	At     time.Time `json:"at"`
}

// Comments keeps the comments of the visitors (see comments.go).
type Comments interface {
	// AddComment keeps a new comment (or a reply of the site) with its markers; limits, the most comments that may wait
	// on its page and on its site (ErrFull: as many wait), counts only for one that waits.
	AddComment(ctx context.Context, site string, comment Comment, limits CommentLimits) error
	// PutComment writes a comment anew, with its markers and what its page shows.
	PutComment(ctx context.Context, site string, comment Comment) error
	// UpdateComment changes a comment of a page under a lock of its own: change gets the comment as it is now and
	// changes it, or answers ErrUnchanged to leave it as it is (UpdateComment answers the comment then, and no
	// error); the comment is written with its markers and what its page shows.
	UpdateComment(ctx context.Context, site, page, id string, change func(*Comment) error) (Comment, error)
	// Comment is a comment of a page (ErrNotFound: there is none).
	Comment(ctx context.Context, site, page, id string) (Comment, error)
	// RemoveComment takes a comment away whole, with its markers.
	RemoveComment(ctx context.Context, site, page, id string) error
	// ShownComments are the comments a page shows, the oldest first.
	ShownComments(ctx context.Context, site, page string) ([]Comment, error)
	// PageComments are every comment of a page, the oldest first.
	PageComments(ctx context.Context, site, page string) ([]Comment, error)
	// SiteComments are the comments of a site in a state ("": all of them), the newest first.
	SiteComments(ctx context.Context, site, state string) ([]Comment, error)
	// AddPendingComment keeps the comment of a guest until its address confirms it; PendingComment reads it,
	// DeletePendingComment takes it away.
	AddPendingComment(ctx context.Context, site string, comment Comment) error
	PendingComment(ctx context.Context, site, page, id string) (Comment, error)
	DeletePendingComment(ctx context.Context, site, page, id string) error
	// Approved says whether a writer has an approved comment on the site; Approve notes that they have.
	Approved(ctx context.Context, site, writer string) (bool, error)
	Approve(ctx context.Context, site, writer string) error
	// Blocked is the block list of the site; SetBlocked writes it.
	Blocked(ctx context.Context, site string) ([]BlockedWriter, error)
	SetBlocked(ctx context.Context, site string, blocked []BlockedWriter) error
	// CommentEvents are the new comments of a site the editorial server has yet to tell of; DeleteCommentEvent takes
	// one away once it told of it.
	CommentEvents(ctx context.Context, site string) ([]Comment, error)
	DeleteCommentEvent(ctx context.Context, site, page, id string) error
	// ReportEvents are the comments of a site with new reports the editorial server has yet to tell of; AddReportEvent
	// notes one, DeleteReportEvent takes it away once it told of it.
	ReportEvents(ctx context.Context, site string) ([]Comment, error)
	AddReportEvent(ctx context.Context, site, page, id string) error
	DeleteReportEvent(ctx context.Context, site, page, id string) error
	// MoveComments takes the comments of a page along to another address; DropComments takes them all away.
	MoveComments(ctx context.Context, site, from, to string) error
	DropComments(ctx context.Context, site, page string) error
	// ExpireComments takes away the refused comments and those that waited for their address whose time is over.
	ExpireComments(ctx context.Context) (int, error)
}

// CommentLimits are the most comments that may wait on a page and on a site (0: no limit).
type CommentLimits struct{ Page, Site int }

// commentID is what the ID of a comment looks like (see newEntryID); pageHash the key of a page.
var (
	commentID = entryID
	pageHash  = regexp.MustCompile(`^[0-9a-f]{16}$`)
)

func (s *ObjectStore) commentDir(site, page string) (string, error) {
	dir, err := s.siteDir(site)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(page, "/") {
		return "", fmt.Errorf("%w: page %q", ErrInvalidComment, page)
	}
	return dir + "/comments/" + hashOf(page, 16), nil
}

// marker is the name of the marker of a comment: the hash of its page and its ID.
func marker(page, id string) string { return hashOf(page, 16) + "." + id }

// AddComment writes the comment, its page and its markers; one that waits only while fewer than the limits wait.
func (s *ObjectStore) AddComment(ctx context.Context, site string, comment Comment, limits CommentLimits) error {
	dir, err := s.commentDir(site, comment.Page)
	if err != nil {
		return err
	}
	if !commentID.MatchString(comment.ID) {
		return fmt.Errorf("%w: comment %q", ErrInvalidComment, comment.ID)
	}
	if comment.State == CommentWaiting && (limits.Page > 0 || limits.Site > 0) {
		waiting, err := s.bucket.List(ctx, "sites/"+site+"/comments-waiting")
		if err != nil {
			return err
		}
		onPage := 0
		for _, item := range waiting {
			if strings.HasPrefix(item.Name, hashOf(comment.Page, 16)+".") {
				onPage++
			}
		}
		if (limits.Site > 0 && len(waiting) >= limits.Site) || (limits.Page > 0 && onPage >= limits.Page) {
			return ErrFull
		}
	}
	pageFile := map[string]string{"page": comment.Page, "lang": comment.Lang}
	if err := s.write(ctx, dir+"/page.json", pageFile); err != nil {
		return err
	}
	data, err := encode(comment)
	if err != nil {
		return err
	}
	if err := s.bucket.Create(ctx, dir+"/items/"+comment.ID+".json", data); errors.Is(err, objectstore.ErrExists) {
		return ErrExists
	} else if err != nil {
		return err
	}
	if err := s.markers(ctx, site, comment); err != nil {
		return err
	}
	if comment.Site == "" && comment.DecidedBy != ImportDecider { // a reply of the site, an import need no telling
		event := "sites/" + site + "/comments-events/" + marker(comment.Page, comment.ID)
		if err := s.bucket.Put(ctx, event, nil); err != nil {
			return err
		}
	}
	return s.updateShown(ctx, site, comment, false)
}

// PutComment writes the comment anew, with its markers and what its page shows.
func (s *ObjectStore) PutComment(ctx context.Context, site string, comment Comment) error {
	dir, err := s.commentDir(site, comment.Page)
	if err != nil {
		return err
	}
	if !commentID.MatchString(comment.ID) {
		return fmt.Errorf("%w: comment %q", ErrInvalidComment, comment.ID)
	}
	if err := s.write(ctx, dir+"/items/"+comment.ID+".json", comment); err != nil {
		return err
	}
	if err := s.markers(ctx, site, comment); err != nil {
		return err
	}
	return s.updateShown(ctx, site, comment, false)
}

// markers sets the markers the comment has (see commentMarkers) and takes away the others.
func (s *ObjectStore) markers(ctx context.Context, site string, comment Comment) error {
	name := marker(comment.Page, comment.ID)
	for _, kind := range commentMarkers {
		key := "sites/" + site + "/" + kind.folder + "/" + name
		var err error
		if kind.has(comment) {
			err = s.bucket.Put(ctx, key, nil)
		} else {
			err = s.bucket.Delete(ctx, key)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// UpdateComment changes the comment under its lock (see Comments.UpdateComment).
func (s *ObjectStore) UpdateComment(
	ctx context.Context, site, page, id string, change func(*Comment) error,
) (Comment, error) {
	dir, err := s.commentDir(site, page)
	if err != nil {
		return Comment{}, err
	}
	if !commentID.MatchString(id) {
		return Comment{}, ErrNotFound
	}
	unlock, err := s.bucket.Lock(ctx, dir+"/items/"+id)
	if err != nil {
		return Comment{}, err
	}
	defer unlock()
	comment, err := s.Comment(ctx, site, page, id)
	if err != nil {
		return Comment{}, err
	}
	if err := change(&comment); errors.Is(err, ErrUnchanged) {
		return comment, nil
	} else if err != nil {
		return Comment{}, err
	}
	comment.ID, comment.Page = id, page
	return comment, s.PutComment(ctx, site, comment)
}

// updateShown puts the comment into what its page shows, or takes it out (gone, or not shown), under the lock of the
// page.
func (s *ObjectStore) updateShown(ctx context.Context, site string, comment Comment, gone bool) error {
	dir, err := s.commentDir(site, comment.Page)
	if err != nil {
		return err
	}
	unlock, err := s.bucket.Lock(ctx, dir+"/shown")
	if err != nil {
		return err
	}
	defer unlock()
	var shown []Comment
	if _, err := s.readJSON(ctx, dir+"/shown.json", &shown); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	at := slices.IndexFunc(shown, func(c Comment) bool { return c.ID == comment.ID })
	switch keep := !gone && comment.State == CommentShown; {
	case keep && at >= 0:
		shown[at] = comment
	case keep:
		shown = append(shown, comment)
		slices.SortFunc(shown, func(a, b Comment) int { return strings.Compare(a.ID, b.ID) })
	case at >= 0:
		shown = slices.Delete(shown, at, at+1)
	default:
		return nil // not shown before, nor now
	}
	if len(shown) == 0 {
		return s.bucket.Delete(ctx, dir+"/shown.json")
	}
	return s.write(ctx, dir+"/shown.json", shown)
}

// Comment reads a comment of a page.
func (s *ObjectStore) Comment(ctx context.Context, site, page, id string) (Comment, error) {
	dir, err := s.commentDir(site, page)
	if err != nil {
		return Comment{}, err
	}
	if !commentID.MatchString(id) {
		return Comment{}, ErrNotFound
	}
	var comment Comment
	_, err = s.readJSON(ctx, dir+"/items/"+id+".json", &comment)
	return comment, err
}

// RemoveComment takes the comment away whole: its object, its markers and its place on the page.
func (s *ObjectStore) RemoveComment(ctx context.Context, site, page, id string) error {
	comment, err := s.Comment(ctx, site, page, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.updateShown(ctx, site, comment, true); err != nil {
		return err
	}
	name := marker(page, id)
	for _, folder := range commentFolders {
		if err := s.bucket.Delete(ctx, "sites/"+site+"/"+folder+"/"+name); err != nil {
			return err
		}
	}
	dir, _ := s.commentDir(site, page)
	return s.bucket.Delete(ctx, dir+"/items/"+id+".json")
}

// ShownComments reads what the page shows.
func (s *ObjectStore) ShownComments(ctx context.Context, site, page string) ([]Comment, error) {
	dir, err := s.commentDir(site, page)
	if err != nil {
		return nil, err
	}
	var shown []Comment
	if _, err := s.readJSON(ctx, dir+"/shown.json", &shown); err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	return shown, nil
}

// PageComments reads every comment of the page.
func (s *ObjectStore) PageComments(ctx context.Context, site, page string) ([]Comment, error) {
	dir, err := s.commentDir(site, page)
	if err != nil {
		return nil, err
	}
	return s.readComments(ctx, dir+"/items")
}

// readComments reads the comments in folder, the oldest first.
func (s *ObjectStore) readComments(ctx context.Context, folder string) ([]Comment, error) {
	listed, err := s.bucket.List(ctx, folder)
	if err != nil {
		return nil, err
	}
	var comments []Comment
	for _, item := range listed {
		if item.Dir || !strings.HasSuffix(item.Name, ".json") {
			continue
		}
		var comment Comment
		if _, err := s.readJSON(ctx, folder+"/"+item.Name, &comment); errors.Is(err, ErrNotFound) {
			continue // taken away meanwhile
		} else if err != nil {
			return nil, err
		}
		comments = append(comments, comment)
	}
	return comments, nil
}

// SiteComments reads the comments of the site in a state: those that wait and the refused ones by their markers, those
// shown by what each page shows, all of them page by page.
func (s *ObjectStore) SiteComments(ctx context.Context, site, state string) ([]Comment, error) {
	dir, err := s.siteDir(site)
	if err != nil {
		return nil, err
	}
	var comments []Comment
	switch state {
	case CommentWaiting, CommentRefused, CommentReported:
		comments, err = s.marked(ctx, site, "comments-"+state)
	default:
		pages, err := s.bucket.List(ctx, dir+"/comments")
		if err != nil {
			return nil, err
		}
		for _, page := range pages {
			if !page.Dir || !pageHash.MatchString(page.Name) {
				continue
			}
			var found []Comment
			if state == CommentShown {
				_, err = s.readJSON(ctx, dir+"/comments/"+page.Name+"/shown.json", &found)
				if errors.Is(err, ErrNotFound) {
					err = nil
				}
			} else {
				found, err = s.readComments(ctx, dir+"/comments/"+page.Name+"/items")
			}
			if err != nil {
				return nil, err
			}
			comments = append(comments, found...)
		}
	}
	if err != nil {
		return nil, err
	}
	slices.SortFunc(comments, func(a, b Comment) int { return strings.Compare(b.ID, a.ID) })
	return comments, nil
}

// marked reads the comments whose markers lie in folder of the site; a marker whose comment is gone goes too.
func (s *ObjectStore) marked(ctx context.Context, site, folder string) ([]Comment, error) {
	dir := "sites/" + site
	listed, err := s.bucket.List(ctx, dir+"/"+folder)
	if err != nil {
		return nil, err
	}
	var comments []Comment
	for _, item := range listed {
		hash, id, ok := strings.Cut(item.Name, ".")
		if item.Dir || !ok || !pageHash.MatchString(hash) || !commentID.MatchString(id) {
			continue
		}
		var comment Comment
		_, err := s.readJSON(ctx, dir+"/comments/"+hash+"/items/"+id+".json", &comment)
		if errors.Is(err, ErrNotFound) {
			if err := s.bucket.Delete(ctx, dir+"/"+folder+"/"+item.Name); err != nil {
				return nil, err
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		comments = append(comments, comment)
	}
	return comments, nil
}

// AddPendingComment writes the comment to pending/ of its page.
func (s *ObjectStore) AddPendingComment(ctx context.Context, site string, comment Comment) error {
	dir, err := s.commentDir(site, comment.Page)
	if err != nil {
		return err
	}
	if !commentID.MatchString(comment.ID) {
		return fmt.Errorf("%w: comment %q", ErrInvalidComment, comment.ID)
	}
	data, err := encode(comment)
	if err != nil {
		return err
	}
	return s.bucket.Create(ctx, dir+"/pending/"+comment.ID+".json", data)
}

// PendingComment reads a comment that waits for its address, while its time is not over.
func (s *ObjectStore) PendingComment(ctx context.Context, site, page, id string) (Comment, error) {
	dir, err := s.commentDir(site, page)
	if err != nil {
		return Comment{}, err
	}
	if !commentID.MatchString(id) {
		return Comment{}, ErrNotFound
	}
	var comment Comment
	if _, err := s.readJSON(ctx, dir+"/pending/"+id+".json", &comment); err != nil {
		return Comment{}, err
	}
	if !comment.Until.IsZero() && !s.Now().Before(comment.Until) {
		return Comment{}, ErrNotFound
	}
	return comment, nil
}

// DeletePendingComment takes a comment that waited for its address away.
func (s *ObjectStore) DeletePendingComment(ctx context.Context, site, page, id string) error {
	dir, err := s.commentDir(site, page)
	if err != nil {
		return err
	}
	if !commentID.MatchString(id) {
		return nil
	}
	return s.bucket.Delete(ctx, dir+"/pending/"+id+".json")
}

func (s *ObjectStore) writerKey(site, writer string) (string, error) {
	dir, err := s.siteDir(site)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(writer))
	return dir + "/comments-writers/" + hex.EncodeToString(sum[:]), nil
}

// Approved says whether the writer has an approved comment on the site.
func (s *ObjectStore) Approved(ctx context.Context, site, writer string) (bool, error) {
	key, err := s.writerKey(site, writer)
	if err != nil || writer == "" {
		return false, err
	}
	_, err = s.bucket.Get(ctx, key)
	if errors.Is(err, objectstore.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// Approve notes that the writer has an approved comment on the site.
func (s *ObjectStore) Approve(ctx context.Context, site, writer string) error {
	key, err := s.writerKey(site, writer)
	if err != nil || writer == "" {
		return err
	}
	return s.bucket.Put(ctx, key, nil)
}

// Blocked reads the block list of the site.
func (s *ObjectStore) Blocked(ctx context.Context, site string) ([]BlockedWriter, error) {
	dir, err := s.siteDir(site)
	if err != nil {
		return nil, err
	}
	var blocked []BlockedWriter
	if _, err := s.readJSON(ctx, dir+"/comments-blocked.json", &blocked); err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	return blocked, nil
}

// SetBlocked writes the block list of the site.
func (s *ObjectStore) SetBlocked(ctx context.Context, site string, blocked []BlockedWriter) error {
	dir, err := s.siteDir(site)
	if err != nil {
		return err
	}
	if len(blocked) == 0 {
		return s.bucket.Delete(ctx, dir+"/comments-blocked.json")
	}
	return s.write(ctx, dir+"/comments-blocked.json", blocked)
}

// CommentEvents reads the new comments of the site the editorial server has yet to tell of.
func (s *ObjectStore) CommentEvents(ctx context.Context, site string) ([]Comment, error) {
	if _, err := s.siteDir(site); err != nil {
		return nil, err
	}
	events, err := s.marked(ctx, site, "comments-events")
	slices.SortFunc(events, func(a, b Comment) int { return strings.Compare(a.ID, b.ID) })
	return events, err
}

// DeleteCommentEvent takes away the marker of a new comment.
func (s *ObjectStore) DeleteCommentEvent(ctx context.Context, site, page, id string) error {
	if _, err := s.siteDir(site); err != nil {
		return err
	}
	return s.bucket.Delete(ctx, "sites/"+site+"/comments-events/"+marker(page, id))
}

// ReportEvents reads the comments of the site with new reports the editorial server has yet to tell of.
func (s *ObjectStore) ReportEvents(ctx context.Context, site string) ([]Comment, error) {
	if _, err := s.siteDir(site); err != nil {
		return nil, err
	}
	events, err := s.marked(ctx, site, "comments-reports")
	slices.SortFunc(events, func(a, b Comment) int { return strings.Compare(a.ID, b.ID) })
	return events, err
}

// AddReportEvent notes that a comment has a new report to tell of.
func (s *ObjectStore) AddReportEvent(ctx context.Context, site, page, id string) error {
	if _, err := s.commentDir(site, page); err != nil {
		return err
	}
	if !commentID.MatchString(id) {
		return fmt.Errorf("%w: comment %q", ErrInvalidComment, id)
	}
	return s.bucket.Put(ctx, "sites/"+site+"/comments-reports/"+marker(page, id), nil)
}

// DeleteReportEvent takes away the marker of the new reports of a comment.
func (s *ObjectStore) DeleteReportEvent(ctx context.Context, site, page, id string) error {
	if _, err := s.siteDir(site); err != nil {
		return err
	}
	return s.bucket.Delete(ctx, "sites/"+site+"/comments-reports/"+marker(page, id))
}

// MoveComments takes every comment of the page from along to the page to, with its markers.
func (s *ObjectStore) MoveComments(ctx context.Context, site, from, to string) error {
	comments, err := s.PageComments(ctx, site, from)
	if err != nil || len(comments) == 0 {
		return err
	}
	for _, comment := range comments {
		moved := comment
		moved.Page = to
		if err := s.AddComment(ctx, site, moved, CommentLimits{}); err != nil && !errors.Is(err, ErrExists) {
			return err
		}
		if err := s.bucket.Delete(ctx, "sites/"+site+"/comments-events/"+marker(to, moved.ID)); err != nil {
			return err
		}
	}
	return s.DropComments(ctx, site, from)
}

// DropComments takes every comment of the page away, with its markers.
func (s *ObjectStore) DropComments(ctx context.Context, site, page string) error {
	dir, err := s.commentDir(site, page)
	if err != nil {
		return err
	}
	hash := hashOf(page, 16)
	for _, folder := range commentFolders {
		listed, err := s.bucket.List(ctx, "sites/"+site+"/"+folder)
		if err != nil {
			return err
		}
		for _, item := range listed {
			if strings.HasPrefix(item.Name, hash+".") {
				if err := s.bucket.Delete(ctx, "sites/"+site+"/"+folder+"/"+item.Name); err != nil {
					return err
				}
			}
		}
	}
	return s.bucket.DeleteAll(ctx, dir)
}

// ExpireComments takes away, on every site, the refused comments and those that waited for their address whose time
// is over.
func (s *ObjectStore) ExpireComments(ctx context.Context) (int, error) {
	sites, err := s.bucket.List(ctx, "sites")
	if err != nil {
		return 0, err
	}
	now, gone := s.Now(), 0
	for _, entry := range sites {
		if !entry.Dir {
			continue
		}
		site := entry.Name
		refused, err := s.marked(ctx, site, "comments-refused")
		if err != nil {
			return gone, err
		}
		for _, comment := range refused {
			if !comment.Until.IsZero() && !now.Before(comment.Until) {
				if err := s.RemoveComment(ctx, site, comment.Page, comment.ID); err != nil {
					return gone, err
				}
				gone++
			}
		}
		pages, err := s.bucket.List(ctx, "sites/"+site+"/comments")
		if err != nil {
			return gone, err
		}
		for _, page := range pages {
			if !page.Dir || !pageHash.MatchString(page.Name) {
				continue
			}
			folder := "sites/" + site + "/comments/" + page.Name + "/pending"
			pending, err := s.readComments(ctx, folder)
			if err != nil {
				return gone, err
			}
			for _, comment := range pending {
				if !comment.Until.IsZero() && !now.Before(comment.Until) {
					if err := s.bucket.Delete(ctx, path.Join(folder, comment.ID+".json")); err != nil {
						return gone, err
					}
					gone++
				}
			}
		}
	}
	return gone, nil
}
