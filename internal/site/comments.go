package site

import (
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/authz"
)

// typeName is what the name of a page type looks like, as comments.types names it.
var typeName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

// Comments are the settings of the comments of the visitors below the pages of a site (see "Comments" in
// docs/SITES.md): the types whose pages take them, who may write, how they are moderated, when they end, who hears of
// those that wait, and the house rules shown in the form. Nil: the site takes no comments.
type Comments struct {
	// Types are the page types whose pages take comments, such as article. A page says more in its metadata comments
	// (see CommentsOn).
	Types []string `yaml:"types,omitempty,flow" json:"types"`
	// Who may write: CommentsGuests (the default), visitors with an account and guests whose address a link of an
	// e-mail confirms; CommentsAccounts, visitors signed in alone.
	Who string `yaml:"who,omitempty" json:"who"`
	// Moderation: ModerationAll (the default), every comment waits for a moderator; ModerationFirst, a comment waits
	// while its writer has none that was approved; ModerationNone, every comment shows at once.
	Moderation string `yaml:"moderation,omitempty" json:"moderation"`
	// CloseAfter is how many days after the date of a page (its metadata date) its comments end: they show, and the
	// form does not. 0: never.
	CloseAfter int `yaml:"close_after,omitempty" json:"close_after"`
	// Notify are addresses that hear of every comment that waits, besides the people who moderate.
	Notify []string `yaml:"notify,omitempty,flow" json:"notify"`
	// Rules are the house rules, shown in the form above its button, and given to the AI service with each comment it
	// checks.
	Rules string `yaml:"rules,omitempty" json:"rules"`
	// Check is what the answer of the AI service about a comment does, where the site names the function comments
	// among those of the AI service (ai: [comments]): CheckHint (the default) or CheckDecide (see CommentCheck).
	Check string `yaml:"check,omitempty" json:"check"`
}

// What the answer of the AI service about a comment does (see Comments.Check).
const (
	// CheckHint: a comment the model takes for spam is refused as spam; everything else goes on as the moderation
	// says, with the answer beside it for the people who moderate.
	CheckHint = "hint"
	// CheckDecide: besides, in the modes all and first a comment the model finds fitting shows without a moderator,
	// and in the mode none one it finds against the rules goes back to waiting. A comment is the input of the model,
	// so a clever text may show until a moderator or the reports of the visitors take it back.
	CheckDecide = "decide"
)

// Who may write comments, and how they are moderated (see Comments).
const (
	CommentsGuests   = "guests"
	CommentsAccounts = "accounts"
	ModerationAll    = "all"
	ModerationFirst  = "first"
	ModerationNone   = "none"
)

// The settings of a page about its comments, its metadata comments (see CommentsOn).
const (
	CommentsOpen   = "open"   // open past close_after too
	CommentsClosed = "closed" // they show, the form does not
	CommentsOff    = "off"    // none show
)

// maxCommentRules is how long the house rules may be, in letters; maxCloseAfter how many days close_after may be.
const (
	maxCommentRules = 2000
	maxCloseAfter   = 3650
)

// Clone is a copy of the settings that shares nothing with them.
func (c *Comments) Clone() *Comments {
	if c == nil {
		return nil
	}
	out := *c
	out.Types, out.Notify = slices.Clone(c.Types), slices.Clone(c.Notify)
	return &out
}

// CommentWriters is who may write the comments of the site: CommentsGuests or CommentsAccounts.
func (s *Site) CommentWriters() string {
	if s.Comments == nil || s.Comments.Who == "" {
		return CommentsGuests
	}
	return s.Comments.Who
}

// CommentModeration is how the comments of the site are moderated: ModerationAll, ModerationFirst or ModerationNone.
func (s *Site) CommentModeration() string {
	if s.Comments == nil || s.Comments.Moderation == "" {
		return ModerationAll
	}
	return s.Comments.Moderation
}

// CommentCheck is what the answer of the AI service about a comment does: CheckHint or CheckDecide.
func (s *Site) CommentCheck() string {
	if s.Comments == nil || s.Comments.Check == "" {
		return CheckHint
	}
	return s.Comments.Check
}

// ChecksComments says whether the site has the AI service check its comments: it names the function among those of
// the service (see Site.AI).
func (s *Site) ChecksComments() bool {
	return s.Comments != nil && s.UsesAI(ai.Comments)
}

// Moderates says whether who moderates the comments of the visitors of the site: whoever publishes it (see
// Publishes), and whoever has the role moderator where the site admits them (see Admits), which moderates comments
// and does nothing else.
func (s *Site) Moderates(who *authz.Principal) bool {
	return s.Publishes(who) || (who.Has(roleModerator) && s.Admits(who))
}

// CommentsOn says what a page of the type typ, with the setting setting (its metadata comments) and the date date
// (zero: none), shows at now: shown, its comments; open, the form to write one. closes is when the form goes, where
// that is still to come (zero: never, or gone): the page changes then. The site's settings decide where the page says
// nothing; a page may close its comments, switch them off, or keep them open past close_after.
func (s *Site) CommentsOn(typ, setting string, date, now time.Time) (shown, open bool, closes time.Time) {
	if s.Comments == nil || !slices.Contains(s.Comments.Types, typ) {
		return false, false, time.Time{}
	}
	switch setting {
	case CommentsOff:
		return false, false, time.Time{}
	case CommentsClosed:
		return true, false, time.Time{}
	case CommentsOpen:
		return true, true, time.Time{}
	}
	if s.Comments.CloseAfter == 0 || date.IsZero() {
		return true, true, time.Time{}
	}
	closes = date.AddDate(0, 0, s.Comments.CloseAfter)
	if !now.Before(closes) {
		return true, false, time.Time{}
	}
	return true, true, closes
}

// normalizeComments checks the settings of the comments.
func (s *Site) normalizeComments() error {
	settings := s.Comments
	if settings == nil {
		return nil
	}
	if len(settings.Types) == 0 {
		return errors.New("comments needs the types whose pages take them (comments.types, such as [article])")
	}
	for i, typ := range settings.Types {
		if !typeName.MatchString(typ) || slices.Contains(settings.Types[:i], typ) {
			return fmt.Errorf("invalid type %q in comments.types (the name of a page type, once)", typ)
		}
	}
	switch settings.Who {
	case "", CommentsGuests, CommentsAccounts:
	default:
		return fmt.Errorf("invalid comments.who %q (guests or accounts)", settings.Who)
	}
	switch settings.Moderation {
	case "", ModerationAll, ModerationFirst, ModerationNone:
	default:
		return fmt.Errorf("invalid comments.moderation %q (all, first or none)", settings.Moderation)
	}
	if settings.CloseAfter < 0 || settings.CloseAfter > maxCloseAfter {
		return fmt.Errorf("invalid comments.close_after %d (days, 0 to %d; 0: never)",
			settings.CloseAfter, maxCloseAfter)
	}
	for _, address := range settings.Notify {
		if parsed, err := mail.ParseAddress(address); err != nil || parsed.Address != address || parsed.Name != "" {
			return fmt.Errorf("invalid address %q in comments.notify (e.g. office@example.org)", address)
		}
	}
	if utf8.RuneCountInString(settings.Rules) > maxCommentRules {
		return fmt.Errorf("comments.rules are longer than %d letters", maxCommentRules)
	}
	switch settings.Check {
	case "", CheckHint, CheckDecide:
	default:
		return fmt.Errorf("invalid comments.check %q (hint or decide)", settings.Check)
	}
	if settings.Check != "" && !s.UsesAI(ai.Comments) {
		return fmt.Errorf("comments.check needs the AI service to check the comments (ai: [%s])", ai.Comments)
	}
	if s.BaseURL == "" {
		return errors.New("comments need the public address of the site (base_url) for the links of their e-mails")
	}
	return nil
}
