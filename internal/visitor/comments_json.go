package visitor

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/camus-cms/camus/internal/site"
)

// The comments of a page as JSON, for a frontend of its own (see "Comments" in docs/SITES.md): GET
// /-/comments.json?page=<address> answers what the block of the comments shows below the page, the same for
// everybody: the threads of the page of the list part (?part=2: the earlier ones; 1, the newest, by default), each
// with its replies, the oldest first, and whether the form takes comments now. Only a page that everybody may see and
// that takes comments by its type and its settings has them; another address is answered 404. A frontend on another
// origin may read it, and a cache keep it for listFor, as long as the live server keeps the comments it read.

// CommentsJSON is the address of the comments of a page as JSON, below the prefix of the functions of a site.
const CommentsJSON = "comments.json"

// jsonComments is the answer of CommentsJSON.
type jsonComments struct {
	Page     string `json:"page"` // its address, as the request named it
	Language string `json:"language,omitempty"`
	// Open: the form takes comments now; Closes is when it stops, where that is to come.
	Open   bool       `json:"open"`
	Closes *time.Time `json:"closes,omitempty"`
	// Count is how many comments the page shows, replies among them; Part is the page of the list this is, Parts how
	// many there are (commentThreads threads each).
	Count    int           `json:"count"`
	Part     int           `json:"part"`
	Parts    int           `json:"parts"`
	Comments []jsonComment `json:"comments"`
}

// jsonComment is a comment that shows, as JSON: what the list of the page shows of it.
type jsonComment struct {
	ID string    `json:"id"`
	At time.Time `json:"at"`
	// Name and Text are what its writer wrote, the text plain; Site marks a reply of the editorial team. A comment
	// that was deleted while replies stood below it has neither, and Deleted.
	Name    string        `json:"name,omitempty"`
	Text    string        `json:"text,omitempty"`
	Site    bool          `json:"site,omitempty"`
	Deleted bool          `json:"deleted,omitempty"`
	Answers string        `json:"answers,omitempty"` // the reply below the same comment it answers
	Replies []jsonComment `json:"replies,omitempty"`
}

// commentsJSON answers CommentsJSON.
func (s *Service) commentsJSON(w http.ResponseWriter, r *http.Request, st *site.Site) {
	headers := w.Header()
	headers.Set("Access-Control-Allow-Origin", "*")
	headers.Set("X-Content-Type-Options", "nosniff")
	query := r.URL.Query()
	address := query.Get("page")
	page, ok := s.offer(r, st).Comments[s.sitePath(r, st, address)]
	shown, open, closes := false, false, time.Time{}
	if ok {
		shown, open, closes = st.CommentsOn(page.Type, page.Setting, page.Date, s.cfg.Now())
	}
	if !shown || s.cfg.Comments == nil {
		headers.Set("Cache-Control", "public, max-age=60")
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "the page has no comments"})
		return
	}
	comments, ok := s.listed(st, page.Path)
	if !ok {
		var err error
		if comments, err = s.cfg.Comments.ShownComments(r.Context(), st.Name, page.Path); err != nil {
			s.cfg.Log.WarnContext(r.Context(), "comments: the comments of a page could not be read", "site", st.Name,
				"page", page.Path, "err", err)
			headers.Set("Cache-Control", "no-store")
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the comments could not be read"})
			return
		}
		s.keepListed(st, page.Path, comments)
	}
	number, _ := strconv.Atoi(query.Get("part"))
	threads, replies := threadsOf(comments)
	start, end, number := part(len(threads), number)
	answer := jsonComments{
		Page: address, Language: page.Lang, Open: open, Count: len(comments), Part: number,
		Parts: max(1, (len(threads)+commentThreads-1)/commentThreads), Comments: []jsonComment{},
	}
	if !closes.IsZero() {
		closes = closes.UTC()
		answer.Closes = &closes
	}
	for _, thread := range threads[start:end] {
		item := jsonOf(thread)
		for _, reply := range replies[thread.ID] {
			item.Replies = append(item.Replies, jsonOf(reply))
		}
		answer.Comments = append(answer.Comments, item)
	}
	headers.Set("Cache-Control", "public, max-age="+strconv.Itoa(int(listFor.Seconds())))
	writeJSON(w, http.StatusOK, answer)
}

// jsonOf is a comment as CommentsJSON shows it, without its replies.
func jsonOf(comment Comment) jsonComment {
	if comment.Deleted {
		return jsonComment{ID: comment.ID, At: comment.At, Deleted: true}
	}
	return jsonComment{
		ID: comment.ID, At: comment.At, Name: comment.Name, Text: comment.Text, Site: comment.Site != "",
		Answers: comment.Answers,
	}
}

// writeJSON answers value as JSON with the status.
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
