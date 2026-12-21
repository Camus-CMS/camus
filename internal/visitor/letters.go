package visitor

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strings"

	"github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/mailhtml"
	"github.com/camus-cms/camus/internal/site"
)

// The e-mails to the visitors go as plain text and as HTML (see package mailhtml): the HTML is the same text, its links
// on a line of their own buttons with what they do, in the frame of the site (templates/mail.gohtml of its theme, else
// the built-in one).

// letter is what an e-mail of a site needs for its HTML besides its text.
type letter struct {
	lang  string // the language of the e-mail
	title string // what the site is called
	// links names the links of the text by what they do (see mailhtml.FromText).
	links mailhtml.Links
	// source is the text the HTML is made of where it is not the text of the e-mail: one with a key of blocks for a
	// paragraph, which stands as blocks has it (the entries of an announcement).
	source  string
	blocks  map[string]template.HTML
	preview string // the line mail programs show beside the subject
	// unsubscribe is the link that ends the subscription the e-mail comes from.
	unsubscribe string
	// frame is the frame of the site where it is not Config.MailFrame (the announcements: the live release's).
	frame func(ctx context.Context, st *site.Site, lang string) mailhtml.Frame
}

// send sends an e-mail of a site, as text and as HTML; a failure is ErrMail.
func (s *Service) send(ctx context.Context, st *site.Site, as letter, msg mail.Message) error {
	msg.HTML = s.html(ctx, st, as, msg)
	if err := s.cfg.Mail.Send(ctx, msg); err != nil {
		return fmt.Errorf("%w: %w", ErrMail, err)
	}
	return nil
}

// html is an e-mail as HTML: its text in the frame of the site, or in the built-in one where that of the theme fails;
// "" where even that fails, and the text goes alone.
func (s *Service) html(ctx context.Context, st *site.Site, as letter, msg mail.Message) string {
	frameOf := as.frame
	if frameOf == nil {
		frameOf = s.cfg.MailFrame
	}
	var frame mailhtml.Frame
	if frameOf != nil {
		frame = frameOf(ctx, st, as.lang)
	}
	view := mailView(st, as, msg)
	out, err := mailhtml.Render(frame, view)
	if err != nil && frame.Template != nil {
		s.cfg.Log.WarnContext(ctx, "the frame of the e-mails of the theme failed, the built-in one stands in",
			"site", st.Name, "err", err)
		out, err = mailhtml.Render(mailhtml.Frame{Settings: frame.Settings}, view)
	}
	if err != nil {
		s.cfg.Log.ErrorContext(ctx, "an e-mail could not be made HTML, it goes as text alone", "site", st.Name,
			"err", err)
		return ""
	}
	return out
}

// mailView is what the frame of an e-mail gets.
func mailView(st *site.Site, as letter, msg mail.Message) mailhtml.View {
	link := strings.TrimSuffix(st.BaseURL, "/")
	view := mailhtml.View{
		Lang: as.lang, Kind: msg.Kind, Subject: msg.Subject, Preview: as.preview,
		Site: mailhtml.Site{Title: as.title, Link: link}, Text: msg.Text, Unsubscribe: as.unsubscribe,
	}
	if link != "" {
		view.Site.Assets = link + "/assets/"
	}
	source := msg.Text
	if as.source != "" {
		source = as.source
	}
	view.Body, view.Footer = mailhtml.FromText(source, as.links, as.blocks)
	return view
}

// Overviews are the overviews of a site that offer a subscription, as the content of the request has them (the
// editorial UI: the working tree).
func (s *Service) Overviews(r *http.Request, st *site.Site) []Overview { return s.overviews(r, st) }

// maxSample is the number of entries in the sample of an announcement.
const maxSample = 3

// SampleAnnouncement is the e-mail the subscribers of an overview would get with its newest entries (at most three) as
// feed has them, to to: the editorial UI shows it, and sends it to whoever wants to try it (SendTest). Its link to end
// the subscription ends none (to subscribed to nothing). That of a newsletter is its newest entry whole, fragment its
// view "mail" (see SampleIssue).
func (s *Service) SampleAnnouncement(ctx context.Context, st *site.Site, list string, feed *Feed, fragment string,
	to Subscriber,
) (mail.Message, error) {
	if feed.Newsletter && len(feed.Entries) > 0 {
		return s.SampleIssue(ctx, st, NewsletterEntry{List: list, Feed: *feed, Entry: feed.Entries[0]}, fragment, to)
	}
	item := &Announcement{
		Site: st.Name, List: list, SiteTitle: feed.Site, Title: feed.Title, Link: feed.Link, Page: feed.Page,
		Footer: feed.Footer, Entries: feed.Entries[:min(len(feed.Entries), maxSample)],
	}
	as, msg, err := s.announcement(st, item, to)
	if err != nil {
		return mail.Message{}, err
	}
	msg.HTML = s.html(ctx, st, as, msg)
	return msg, nil
}

// NewsletterEntry is a page as an entry of a newsletter: the overview (List, its address on the site; Feed without
// its entries), and the page as its entry.
type NewsletterEntry struct {
	List  string
	Feed  Feed
	Entry Entry
}

// SampleIssue is the e-mail of an entry of a newsletter, fragment the HTML of its view "mail", to to (see
// SampleAnnouncement).
func (s *Service) SampleIssue(ctx context.Context, st *site.Site, issue NewsletterEntry, fragment string,
	to Subscriber,
) (mail.Message, error) {
	lang := st.LanguageOf(issue.List)
	content, plain, err := mailhtml.Content(fragment, issue.Entry.Link, s.text(lang, "mail.issue.web"))
	if err != nil {
		return mail.Message{}, err
	}
	feed := issue.Feed
	item := &Announcement{
		Site: st.Name, List: issue.List, SiteTitle: feed.Site, Title: feed.Title, Link: feed.Link, Page: feed.Page,
		Footer: feed.Footer, Entries: []Entry{issue.Entry}, Newsletter: true,
		Issue: &Issue{HTML: string(content), Text: plain},
	}
	as, msg, err := s.issue(st, item, to)
	if err != nil {
		return mail.Message{}, err
	}
	msg.HTML = s.html(ctx, st, as, msg)
	return msg, nil
}

// The states of an entry of a newsletter (see IssueState).
const (
	IssueNew     = "new"     // it goes out a while after it is live
	IssueWaiting = "waiting" // it is live and goes out soon (or, with IssueState.Failed, once its e-mail can be made)
	IssueSent    = "sent"    // it went out (or goes out now): IssueState.Sent says how
	IssueKnown   = "known"   // the overview knew it already (before it sent its entries, or long ago): goes to nobody
)

// IssueState is what became of an entry of a newsletter, and how many subscribers the newsletter has; Failed: why its
// e-mail could not be made at the last try (it waits, and is tried again).
type IssueState struct {
	Subscribers int    `json:"subscribers"`
	State       string `json:"state"`
	Sent        *Sent  `json:"sent,omitempty"`
	Failed      string `json:"failed,omitempty"`
}

// IssueOf is what became of an entry of the newsletter list of a site.
func (s *Service) IssueOf(ctx context.Context, st *site.Site, list string, entry Entry) (IssueState, error) {
	subscribers, err := s.Subscribers(ctx, st, list)
	if err != nil {
		return IssueState{}, err
	}
	out := IssueState{Subscribers: len(subscribers), State: IssueNew}
	lists, err := s.Lists(ctx, st)
	if err != nil {
		return out, err
	}
	for _, state := range lists {
		if state.Path != list || !state.Started {
			continue
		}
		for _, sent := range state.Sent {
			if sent.Entry == entry.Link {
				out.State, out.Sent = IssueSent, &sent
				return out, nil
			}
		}
		at := slices.IndexFunc(state.Soon.Waiting, func(w Waiting) bool { return w.ID == entry.ID })
		switch {
		case at >= 0:
			out.State, out.Failed = IssueWaiting, state.Soon.Waiting[at].Failed
		case !state.Soon.Announced[entry.ID].IsZero():
			out.State = IssueKnown
		}
	}
	return out, nil
}

// SendTest sends an e-mail to try how it looks (a sample) to the address it names: its subject says it is a test, and
// it belongs to no list. A failure is ErrMail.
func (s *Service) SendTest(ctx context.Context, msg mail.Message) error {
	msg.Kind, msg.Subject, msg.Header = mailTest, "[Test] "+msg.Subject, nil
	if err := s.cfg.Mail.Send(ctx, msg); err != nil {
		return fmt.Errorf("%w: %w", ErrMail, err)
	}
	return nil
}
