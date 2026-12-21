package site

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode/utf8"
)

// Goal is something the visitors of a site are to do, which the visitor statistics count (see package analytics):
// how many visitors reached it, day by day, and how many times. A goal is reached by a view of a page (Page), or by
// an event (Event) at Path:
//
//	{name: Tickets, page: /tickets/thanks}           # the page after the purchase
//	{name: Events, page: /events/*}                  # any page under /events
//	{name: Program, event: download, path: /program-*.pdf}
//	{name: Newsletter, event: subscribe}              # a subscription, on any subscribe page of the site
//	{name: Shop, event: outbound, path: shop.example.org}  # a link to it followed (with the script of the site)
//
// A path that ends in "*" takes every path that begins with what comes before it. The path of a link to another site
// (outbound) is its host and its path, without "www.", the query and the fragment (shop.example.org/cart); a host
// alone takes every link to the host. Goals are counted from what the
// live servers counted anyway, when the statistics are shown: a new goal counts the days before it as well.
type Goal struct {
	Name  string `yaml:"name"           json:"name"`
	Page  string `yaml:"page,omitempty"  json:"page,omitempty"`  // the public path of a page, or "/prefix*"
	Event string `yaml:"event,omitempty" json:"event,omitempty"` // one of Events
	Path  string `yaml:"path,omitempty"  json:"path,omitempty"`  // where it counts: a file or a form; "": anywhere
}

// The events a goal can name (Goal.Event): a file of the site opened (download), the forms of the visitors (see
// package visitor) taken: a subscription, a registration, a sign-in, a form page sent (form), a comment written
// (comment), and a link to another site followed (outbound), which only the script of the site tells (see
// Site.AnalyticsScript).
const (
	EventDownload  = "download"
	EventSubscribe = "subscribe"
	EventRegister  = "register"
	EventSignIn    = "sign-in"
	EventOutbound  = "outbound"
	EventForm      = "form"
	EventComment   = "comment"
)

// Events are the events a goal can name.
var Events = []string{
	EventDownload, EventSubscribe, EventRegister, EventSignIn, EventOutbound, EventForm, EventComment,
}

// MaxGoals is how many goals a site may have.
const MaxGoals = 50

// maxGoalName is how long the name of a goal may be (in letters).
const maxGoalName = 100

// Reached says whether a page view (event "") or an event at a path reaches the goal.
func (g Goal) Reached(event, at string) bool {
	if g.Event != event {
		return false
	}
	pattern := g.Page
	if event != "" {
		pattern = g.Path
	}
	if event == EventOutbound && pattern != "" && !strings.ContainsAny(pattern, "/*") { // a host: every link to it
		return at == pattern || strings.HasPrefix(at, pattern+"/")
	}
	return pattern == "" && event != "" || Matches(pattern, at)
}

// Matches says whether a path is the one a pattern names, or begins as it does where it ends in "*".
func Matches(pattern, at string) bool {
	if prefix, ok := strings.CutSuffix(pattern, "*"); ok {
		return strings.HasPrefix(at, prefix)
	}
	return pattern == at
}

// NormalizeGoals checks the goals of a site and writes their names and paths clean ("/tickets/" is "/tickets").
func NormalizeGoals(goals []Goal) error {
	if len(goals) > MaxGoals {
		return fmt.Errorf("a site has at most %d goals", MaxGoals)
	}
	for i := range goals {
		goal := &goals[i]
		goal.Name = strings.TrimSpace(goal.Name)
		switch {
		case goal.Name == "":
			return errors.New("a goal needs a name")
		case utf8.RuneCountInString(goal.Name) > maxGoalName:
			return fmt.Errorf("the name of the goal %q is longer than %d letters", goal.Name, maxGoalName)
		case slices.ContainsFunc(goals[:i], func(other Goal) bool { return strings.EqualFold(other.Name, goal.Name) }):
			return fmt.Errorf("the goal %q is named twice", goal.Name)
		case (goal.Page == "") == (goal.Event == ""):
			return fmt.Errorf("the goal %q needs either a page or an event", goal.Name)
		case goal.Event != "" && !slices.Contains(Events, goal.Event):
			return fmt.Errorf("invalid event %q of the goal %q (%s)", goal.Event, goal.Name, strings.Join(Events, ", "))
		case goal.Page != "" && goal.Path != "":
			return fmt.Errorf("the goal %q has a page, a path is for an event", goal.Name)
		}
		var err error
		switch {
		case goal.Event == "":
			goal.Page, err = cleanGoalPath(goal.Page)
		case goal.Path == "":
		case goal.Event == EventOutbound:
			if goal.Path, err = cleanLinkPattern(goal.Path); err != nil {
				return fmt.Errorf("%w of the goal %q (a host, or a host with a path, such as shop.example.org or "+
					"example.org/tickets/*)", err, goal.Name)
			}
		default:
			goal.Path, err = cleanGoalPath(goal.Path)
		}
		if err != nil {
			return fmt.Errorf("%w of the goal %q (a path of the site, such as /tickets/thanks or /events/*)", err,
				goal.Name)
		}
	}
	return nil
}

// cleanLinkPattern is the path of a goal for links to other sites written clean as the statistics count such a link
// (see Goal): "https://www.Example.org/shop/" is example.org/shop.
func cleanLinkPattern(pattern string) (string, error) {
	pattern = strings.TrimSpace(pattern)
	inner := pattern
	for _, scheme := range []string{"https://", "http://"} {
		if rest, ok := strings.CutPrefix(strings.ToLower(inner), scheme); ok {
			inner = inner[len(inner)-len(rest):]
		}
	}
	host, rest, _ := strings.Cut(inner, "/")
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	cleaned, err := cleanGoalPath("/" + rest)
	if !ValidHost(host) || strings.Contains(host, "*") || err != nil {
		return "", fmt.Errorf("invalid address %q", pattern)
	}
	if cleaned == "/" || cleaned == "/*" { // every link to the host
		return host, nil
	}
	return host + cleaned, nil
}

// cleanGoalPath is the path of a goal written clean, with its "*" at the end kept.
func cleanGoalPath(pattern string) (string, error) {
	pattern = strings.TrimSpace(pattern)
	prefix, wild := strings.CutSuffix(pattern, "*")
	if !strings.HasPrefix(pattern, "/") || strings.Contains(prefix, "*") || strings.ContainsAny(pattern, "?#") {
		return "", fmt.Errorf("invalid path %q", pattern)
	}
	if !wild {
		return path.Clean(pattern), nil
	}
	cleaned := path.Clean(prefix)
	if strings.HasSuffix(prefix, "/") && cleaned != "/" { // "/events/*": the pages under /events, not /events-old
		return cleaned + "/*", nil
	}
	return cleaned + "*", nil
}
