package admin

import (
	"context"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/authz"
	camusmail "github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/task"
	"github.com/camus-cms/camus/internal/usersettings"
	"github.com/camus-cms/camus/internal/workspace"
)

// The e-mails of the editorial server to its people (config.Notifies):
//
//   - approvals: whoever may decide about a request for an approval hears of it when it is submitted, and of an
//     emergency they may confirm: the reviewers of its workspace, its managers where they decide (see mayJudge), the
//     publishers otherwise, and where it needs several approvals whoever may give one of them (see judge); never
//     whoever submitted it or wrote some of its changes, who may not decide.
//   - decisions: whoever submitted a request hears what became of it (approved, rejected, confirmed, not live at its
//     time, withdrawn by somebody else), and so do the managers of its workspace.
//   - tasks: whoever is given a task hears of it, and the person a task is for and whoever created it hear of the
//     comments on it.
//   - comments: whoever publishes a site hears of the comments of its visitors that wait for them (see
//     comments_notify.go).
//
// They go to the accounts of the built-in login (with a password or through a provider) that have an e-mail address,
// and to whoever signs in through a gateway that names their address and was seen in the last 30 days (see seen):
// with the roles and groups they had then, since Camus keeps no account of them. Each kind goes to whoever leaves it on
// (usersettings.Settings.Delivery), at once or collected once a day (see digest.go), in the language they chose for the
// UI; nobody gets one of what they did themselves. The events of the approvals come from the Publisher while its locks
// may be held (see Notifier), so they are worked out in the background; the e-mails go through a queue (see
// mail.Queue).

// waitingEvents is how many events of the approvals wait at most to be worked out.
const waitingEvents = 256

// Notifier returns what hears of the events of the approvals (publish.Publisher.Recorded) and what tells the people
// of them by e-mail until ctx ends, in the background; without Mail nobody is told.
func (a *API) Notifier() (recorded func(context.Context, publish.ApprovalEvent), run func(context.Context)) {
	events := make(chan publish.ApprovalEvent, waitingEvents)
	recorded = func(ctx context.Context, event publish.ApprovalEvent) {
		if a.Mail == nil {
			return
		}
		select { // a new request, or one decided, may change what comes due next
		case a.deadlinesWake() <- struct{}{}:
		default:
		}
		select {
		case events <- event:
		default:
			a.Log.ErrorContext(ctx, "an event of the approvals is told nobody: too many wait", "request",
				event.Request, "action", event.Action)
		}
	}
	run = func(ctx context.Context) {
		for {
			select {
			case <-ctx.Done():
				return
			case event := <-events:
				a.notifyApproval(ctx, event)
			}
		}
	}
	return recorded, run
}

// addressee is somebody who may get e-mails, with an address and the roles and groups they have: an account of the
// built-in login, or somebody seen through a gateway.
type addressee struct {
	who   *authz.Principal
	email string
}

// seenFor is how long whoever signs in through a gateway gets e-mails after they were last seen.
const seenFor = 30 * 24 * time.Hour

// seenEvery is how often seen writes down that somebody was seen while nothing about them changed.
const seenEvery = 24 * time.Hour

// seenAt is what seen wrote down last of somebody, and when.
type seenAt struct {
	key string
	at  time.Time
}

// seen remembers how somebody who signs in through a gateway that names their address was seen (usersettings.Seen),
// so that the e-mails reach them while they are not there: when their address, name, roles or groups changed, else
// once a day.
func (a *API) seen(ctx context.Context, who *authz.Principal) {
	if a.Mail == nil || a.UserSettings == nil || who.Source != "header" || who.Email == "" {
		return
	}
	key := strings.Join([]string{who.Email, who.Name, strings.Join(who.Roles, ","), strings.Join(who.Groups, ",")},
		"\n")
	now := time.Now()
	if last, ok := a.lastSeen.Load(who.User); ok && last.(seenAt).key == key && now.Sub(last.(seenAt).at) < seenEvery {
		return
	}
	seen := usersettings.Seen{
		Email: who.Email, Name: who.Name, Roles: append([]string{}, who.Roles...),
		Groups: append([]string{}, who.Groups...), At: now.UTC(),
	}
	if err := a.UserSettings.See(ctx, who.User, seen); err != nil {
		a.Log.ErrorContext(ctx, "remembering the address of a user failed", "user", who.User, "err", err)
		return
	}
	a.lastSeen.Store(who.User, seenAt{key: key, at: now})
}

// addressees are the active accounts of the built-in login that have an address, and whoever signs in through a
// gateway and was seen with one lately.
func (a *API) addressees(ctx context.Context) []addressee {
	var out []addressee
	accounts := map[string]bool{}
	if a.Auth != nil {
		for _, user := range a.Auth.Store.List() {
			accounts[user.Username] = true
			if person, ok := a.addresseeOf(user); ok {
				out = append(out, person)
			}
		}
	}
	if !a.gateway() {
		return out
	}
	people, err := a.UserSettings.People(ctx)
	if err != nil {
		a.Log.ErrorContext(ctx, "reading who was seen through the gateway failed", "err", err)
		return out
	}
	for _, person := range people {
		if found, ok := seenAddressee(person); ok && !accounts[person.User] {
			out = append(out, found)
		}
	}
	return out
}

// gateway says whether people sign in through a gateway, and Camus remembers how they were seen.
func (a *API) gateway() bool {
	return a.Policy != nil && a.Policy.UserHeader != "" && a.UserSettings != nil
}

// addresseeNamed is the addressee of a user (false: they have no address, or there is no such user).
func (a *API) addresseeNamed(ctx context.Context, user string) (addressee, bool) {
	if a.Auth != nil {
		if account, ok := a.Auth.Store.Get(user); ok {
			return a.addresseeOf(account)
		}
	}
	if !a.gateway() {
		return addressee{}, false
	}
	person, err := a.UserSettings.Person(ctx, user)
	if err != nil {
		a.Log.ErrorContext(ctx, "reading the user settings failed", "user", user, "err", err)
		return addressee{}, false
	}
	return seenAddressee(person)
}

func (a *API) addresseeOf(user *auth.User) (addressee, bool) {
	if user.Disabled || user.Email == "" {
		return addressee{}, false
	}
	groups, roles := a.Auth.Memberships(user)
	who := &authz.Principal{User: user.Username, Name: user.Name(), Roles: roles, Groups: groups, Source: "local"}
	return addressee{who: who, email: user.Email}, true
}

// seenAddressee is somebody seen through a gateway with an address lately, with the roles and groups they had then.
func seenAddressee(person usersettings.Person) (addressee, bool) {
	seen := person.Seen
	if seen == nil || seen.Email == "" || time.Since(seen.At) > seenFor {
		return addressee{}, false
	}
	who := &authz.Principal{
		User: person.User, Name: seen.Name, Roles: seen.Roles, Groups: seen.Groups, Source: "header",
	}
	return addressee{who: who, email: seen.Email}, true
}

// displayName is how the e-mails name a user: the display name of their account, or the one the gateway named when
// they were seen, else their user name.
func (a *API) displayName(ctx context.Context, user string) string {
	if a.Auth != nil {
		if account, ok := a.Auth.Store.Get(user); ok {
			return account.Name()
		}
	}
	if a.gateway() {
		if person, err := a.UserSettings.Person(ctx, user); err == nil && person.Seen != nil && person.Seen.Name != "" {
			return person.Seen.Name
		}
	}
	return user
}

// tell sends an e-mail of a kind to somebody who leaves that kind on, written in their language by compose.
func (a *API) tell(
	ctx context.Context, to addressee, kind string, compose func(lang string) (subject, text string),
) {
	if lang, ok := a.mails(ctx, to, kind); ok {
		a.send(ctx, to, lang, kind, compose)
	}
}

// mails says whether somebody leaves a kind of e-mails on, and in which language they get them.
func (a *API) mails(ctx context.Context, to addressee, kind string) (lang string, ok bool) {
	settings := usersettings.Defaults()
	if a.UserSettings != nil {
		var err error
		if settings, err = a.UserSettings.Get(ctx, to.who.User); err != nil {
			a.Log.ErrorContext(ctx, "reading the user settings failed", "user", to.who.User, "err", err)
		}
	}
	return settings.Language, settings.Mails(kind)
}

// send sends somebody an e-mail of a kind in lang, written by compose: at once, or collected with the others of the
// day where they chose so (see digest.go).
func (a *API) send(
	ctx context.Context, to addressee, lang, kind string, compose func(lang string) (subject, text string),
) {
	subject, text := compose(lang)
	if a.collect(ctx, to.who.User, kind, subject, text) {
		return
	}
	address := (&mail.Address{Name: to.who.Name, Address: to.email}).String()
	a.Mail.Add(ctx, camusmail.Message{
		To: address, Subject: subject, Text: text + a.notifyText(lang, "footer", nil), Kind: mailKinds[kind],
	})
}

// mailKinds name the kinds of e-mails for the metrics (camus.mail.kind).
var mailKinds = map[string]string{
	usersettings.MailApprovals: "request", usersettings.MailDecisions: "decision", usersettings.MailTasks: "task",
	usersettings.MailCatalog: "catalog", usersettings.MailOverwritten: "overwritten", mailDigest: "digest",
	usersettings.MailComments: "comments",
}

// link is the line with the address of a place in the UI ("#/approvals/<id>"), or nothing without editorial.url.
func (a *API) link(fragment string) string {
	if a.EditorialURL == "" {
		return ""
	}
	return "\n\n" + a.EditorialURL + "/_camus/ui/" + fragment
}

// notifyApproval tells who is to hear of an event of the approvals.
func (a *API) notifyApproval(ctx context.Context, event publish.ApprovalEvent) {
	request, err := a.Publisher.Request(ctx, event.Request)
	if err != nil {
		a.Log.ErrorContext(ctx, "the request of an event is not there to be told", "request", event.Request,
			"action", event.Action, "err", err)
		return
	}
	space, err := a.workspaceNamed(ctx, request.Workspace)
	if err != nil {
		a.Log.ErrorContext(ctx, "the workspace of a request", "request", request.ID, "err", err)
		return
	}
	names := map[string]string{}
	for _, user := range append([]string{event.By, request.By}, request.Authors...) {
		names[user] = a.displayName(ctx, user)
	}
	about := requestAbout{a: a, request: request, space: space, event: event, names: names}
	switch event.Action {
	case publish.ActionSubmitted, publish.ActionEmergency:
		if request.State == publish.StatePending || request.State == publish.StateEmergency { // not decided yet
			a.tellDeciders(ctx, about)
		}
	case publish.ActionWithdrawn:
		if event.By != request.By {
			a.tellDecision(ctx, about)
		}
	case publish.ActionApproved, publish.ActionRejected, publish.ActionConfirmed, publish.ActionMissed:
		a.tellDecision(ctx, about)
	}
}

// tellDeciders tells who may decide about a request now of it (see judge): where it needs several approvals, whoever
// may give one of them.
func (a *API) tellDeciders(ctx context.Context, about requestAbout) {
	key := "approval"
	if about.event.Action == publish.ActionEmergency {
		key = "emergency"
	}
	required, err := a.requirementsOf(ctx, *about.request)
	if err != nil {
		a.Log.ErrorContext(ctx, "the approvals a request needs", "request", about.request.ID, "err", err)
		return
	}
	for _, person := range a.addressees(ctx) {
		if !person.who.Has(RoleEditor) && !a.Decides(person.who) || about.request.MayDecide(person.who.User) != nil ||
			a.judgeBy(ctx, *about.request, required, person.who).Err != nil {
			continue
		}
		a.tell(ctx, person, usersettings.MailApprovals, func(lang string) (string, string) {
			params := about.params(lang, "")
			return a.notifyText(lang, key+".subj", params), a.notifyText(lang, key+".text", params)
		})
	}
}

// tellDecision tells whoever submitted a request, and the managers of its workspace, what became of it, unless they
// did it themselves.
func (a *API) tellDecision(ctx context.Context, about requestAbout) {
	key := about.event.Action
	if key == publish.ActionWithdrawn && about.event.By == "camus" { // its release could not be prepared
		key = "failed"
	}
	for _, person := range a.addressees(ctx) {
		user := person.who.User
		submitter := user == about.request.By
		if user == about.event.By || !submitter && (about.space == nil || !about.space.Manager(person.who)) {
			continue
		}
		a.tell(ctx, person, usersettings.MailDecisions, func(lang string) (string, string) {
			params := about.params(lang, user)
			subject := about.event.Action
			if key == "failed" {
				subject = publish.ActionWithdrawn
			}
			return a.notifyText(lang, subject+".subj", params), a.notifyText(lang, key+".text", params)
		})
	}
}

// requestAbout is what the e-mails of an event of the approvals say about its request.
type requestAbout struct {
	a       *API
	request *publish.ApprovalRequest
	space   *workspace.Workspace // the workspace it comes from; nil: the working tree
	event   publish.ApprovalEvent
	names   map[string]string // the names of the people it names (see displayName)
}

// name is how the e-mails in lang name a user of the request; "camus" is Camus itself.
func (r requestAbout) name(lang, user string) string {
	if user == "camus" {
		return r.a.notifyText(lang, "camus", nil)
	}
	if name := r.names[user]; name != "" {
		return name
	}
	return user
}

// params fills in the placeholders of the texts in lang, for the addressee reader ("" for who decides: then "whose"
// is not needed).
func (r requestAbout) params(lang, reader string) map[string]string {
	request, api := r.request, r.a
	what := strings.TrimSpace(request.Message)
	if what == "" && r.space != nil {
		what = r.space.Title
	}
	if what == "" {
		what = r.a.notifyText(lang, "what", nil)
	}
	by := r.name(lang, r.event.By)
	// the request opens in its review, where whoever decides looks at its changes
	params := map[string]string{"what": what, "by": by, "link": api.link("#/approvals/" + url.PathEscape(request.ID))}
	if r.space != nil {
		params["from"] = r.a.notifyText(lang, "from", map[string]string{"workspace": r.space.Title})
	} else {
		params["from"] = ""
	}
	loc := api.locationOf(r)
	params["time"] = ""
	if !request.LiveAt.IsZero() {
		params["time"] = r.a.notifyTime(lang, request.LiveAt, loc)
	}
	params["when"] = ""
	if !request.LiveAt.IsZero() && r.event.Action == publish.ActionSubmitted {
		params["when"] = r.a.notifyText(lang, "live.at", params)
	}
	authors := make([]string, 0, len(request.Authors))
	for _, author := range request.Authors {
		authors = append(authors, r.name(lang, author))
	}
	params["authors"] = ""
	if len(authors) > 0 && !slices.Equal(request.Authors, []string{request.By}) {
		params["authors"] = r.a.notifyText(lang, "authors", map[string]string{"authors": strings.Join(authors, ", ")})
	}
	note := strings.TrimSpace(r.event.Note)
	if r.event.Action == publish.ActionEmergency {
		note = strings.TrimSpace(request.Reason)
	}
	params["note"], params["why"] = "", ""
	if note != "" {
		params["note"] = r.a.notifyText(lang, "note", map[string]string{"note": note})
		params["why"] = r.a.notifyText(lang, "why", map[string]string{"why": note})
	}
	whose, whoseSubject := "yours", "yours.subject"
	if reader != request.By {
		whose, whoseSubject = "theirs", "theirs.subject"
	}
	submitter := map[string]string{"what": what, "by": r.name(lang, request.By)}
	params["whose"] = r.a.notifyText(lang, whose, submitter)
	params["Whose"] = capitalize(r.a.notifyText(lang, whoseSubject, submitter))
	params["live"] = r.a.notifyText(lang, "approved.now", nil)
	if r.event.Action == publish.ActionApproved && r.event.Release == "" { // it waits for its time
		params["live"] = r.a.notifyText(lang, "approved.at", params)
	}
	return params
}

// locationOf is the time zone the e-mails about a request give its times in: that of the site of its workspace, or of
// the site it holds changes of, or of the default site.
func (a *API) locationOf(about requestAbout) *time.Location {
	sites := a.sites()
	if about.space != nil {
		if found := sites.Site(about.space.Site); found != nil {
			return found.Location()
		}
	}
	for _, resourcePath := range about.request.Paths {
		if found := sites.ForResource(resourcePath); found != nil {
			return found.Location()
		}
	}
	return a.defaultLocation()
}

// defaultLocation is the time zone of the default site (UTC without one).
func (a *API) defaultLocation() *time.Location {
	for _, found := range a.sites().Sites() {
		if found.Default {
			return found.Location()
		}
	}
	return time.UTC
}

// notifyTask tells the person a task is now for, where whoever gave it to them (by) is somebody else, of the task;
// before is the task as it was ("" for a new one).
func (a *API) notifyTask(ctx context.Context, by, before string, given *task.Task) {
	if a.Mail == nil || given.Assignee == "" || given.Assignee == by || given.Assignee == before {
		return
	}
	person, ok := a.addresseeNamed(ctx, given.Assignee)
	if !ok {
		return
	}
	name := a.displayName(ctx, by)
	a.tell(ctx, person, usersettings.MailTasks, func(lang string) (string, string) {
		params := map[string]string{
			"by": name, "title": given.Title, "link": a.taskLink(given),
			"due": "", "body": "",
		}
		if given.Due != "" {
			params["due"] = a.notifyText(lang, "task.due", map[string]string{"due": given.Due})
		}
		if text := strings.TrimSpace(given.Text); text != "" {
			params["body"] = "\n\n" + text
		}
		return a.notifyText(lang, "task.given.subj", params), a.notifyText(lang, "task.given.text", params)
	})
}

// notifyComment tells the person a task is for, whoever created it and whoever wrote on it before of a comment
// somebody else (by) wrote on it: a conversation reaches those who take part in it. It returns whom it told, or would
// have told had they chosen to hear of it.
func (a *API) notifyComment(ctx context.Context, by, comment string, commented *task.Task) []string {
	if a.Mail == nil {
		return nil
	}
	name := a.displayName(ctx, by)
	users := []string{commented.Assignee, commented.Creator}
	for _, entry := range commented.Log {
		if entry.Kind == task.KindComment {
			users = append(users, entry.User)
		}
	}
	var told []string
	for _, user := range users {
		if user == "" || user == by || slices.Contains(told, user) {
			continue
		}
		told = append(told, user)
		person, ok := a.addresseeNamed(ctx, user)
		if !ok {
			continue
		}
		a.tell(ctx, person, usersettings.MailTasks, func(lang string) (string, string) {
			params := map[string]string{
				"by": name, "title": commented.Title, "comment": strings.TrimSpace(comment),
				"link": a.taskLink(commented),
			}
			return a.notifyText(lang, "task.note.subj", params), a.notifyText(lang, "task.note.text", params)
		})
	}
	return told
}
