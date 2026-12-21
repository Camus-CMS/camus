package admin

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/usersettings"
)

// The deadlines of the approvals (Requirement.Remind, Deadline and Escalate, which the rules give): while a request
// waits for an approval it needs, who may give it hears again once its Remind has passed since the request began, and
// once its Deadline has: the request is overdue for it then, and whoever has one of its Escalate hears so as well. Each
// is told once and recorded in the log of the approvals (publish.ActionReminded, ActionOverdue, with who heard of it),
// which the audit hears of as of every event of it; what came due while the editorial server was down is told when it
// is back. It takes e-mail (config.Notifies): without, nobody is told and nothing recorded. The UI shows when each
// approval is due all the same (see describeRequired).

// deadlinesEvery is how often the editorial server looks at the deadlines at least; it looks again when the next one
// it knows of comes due, and whenever the log of the approvals has a new event.
const deadlinesEvery = time.Minute

// Deadlines tells who is to hear of the deadlines of the approvals, until ctx ends.
func (a *API) Deadlines(ctx context.Context) {
	watch := &deadlines{required: map[string][]Requirement{}}
	wake := a.deadlinesWake()
	loop := a.Alarm.Loop("deadlines of the approvals")
	defer loop.Stop()
	for {
		wait := deadlinesEvery
		next := a.tendDeadlines(ctx, watch, time.Now())
		if !next.IsZero() {
			wait = min(wait, max(time.Until(next), 0))
		}
		if !loop.Sleep(ctx, wait, next, wake) {
			return
		}
	}
}

// deadlinesWake is what wakes Deadlines when the log of the approvals has a new event (see Notifier).
func (a *API) deadlinesWake() chan struct{} {
	a.deadlinesOnce.Do(func() { a.deadlinesWoken = make(chan struct{}, 1) })
	return a.deadlinesWoken
}

// deadlines is what Deadlines keeps between its looks.
type deadlines struct {
	// required: the approvals each waiting request needs, as the rules give them; what a request changes does not
	// change.
	required map[string][]Requirement
	failing  bool // reading the requests failed, which the log of the server has
}

// tendDeadlines tells of the deadlines of the waiting requests that have passed by now and were not told yet, and
// returns when the next one comes due (zero: none it knows of).
func (a *API) tendDeadlines(ctx context.Context, watch *deadlines, now time.Time) (next time.Time) {
	if a.Mail == nil || a.Approval.Rules == nil {
		return time.Time{}
	}
	requests, err := a.Publisher.Undecided(ctx)
	if err != nil {
		if !watch.failing {
			a.Log.ErrorContext(ctx, "the deadlines of the approvals: reading the requests failed", "err", err)
		}
		watch.failing = true
		return time.Time{}
	}
	watch.failing = false
	waiting := map[string]bool{}
	var people []addressee // read once something is due
	for _, request := range requests {
		waiting[request.ID] = true
		required, known := watch.required[request.ID]
		if !known {
			if required, err = a.requirementsOf(ctx, request); err != nil {
				a.Log.ErrorContext(ctx, "the approvals a request needs", "request", request.ID, "err", err)
				continue
			}
			watch.required[request.ID] = required
		}
		remind, overdue, later := dueOf(request, required, now)
		if !later.IsZero() && (next.IsZero() || later.Before(next)) {
			next = later
		}
		if len(remind) == 0 && len(overdue) == 0 {
			continue
		}
		if people == nil {
			people = a.addressees(ctx)
		}
		givers := a.giversOf(ctx, request, required, people)
		if len(overdue) > 0 {
			a.tellDue(ctx, request, publish.ActionOverdue, overdue, givers, people)
		}
		if len(remind) > 0 {
			a.tellDue(ctx, request, publish.ActionReminded, remind, givers, people)
		}
	}
	for id := range watch.required {
		if !waiting[id] {
			delete(watch.required, id)
		}
	}
	return next
}

// dueOf returns the requirements of the request that still wait for approvals and whose people are to be reminded by
// now, and those that are overdue, as far as neither was told yet; and when the next of them comes due after now
// (zero: none).
func dueOf(
	request publish.ApprovalRequest, required []Requirement, now time.Time,
) (remind, overdue []Requirement, next time.Time) {
	if !slices.ContainsFunc(required, func(requirement Requirement) bool {
		return requirement.Remind > 0 || requirement.Deadline > 0
	}) {
		return nil, nil, time.Time{}
	}
	later := func(at time.Time) {
		if next.IsZero() || at.Before(next) {
			next = at
		}
	}
	waiting := waitingFor(request, judging{Required: required, Needs: neededOf(required)})
	for _, requirement := range required {
		if !slices.Contains(waiting, requirement.Name) || slices.Contains(request.Overdue, requirement.Name) {
			continue
		}
		due, remindAt := requirement.due(request), request.At.Add(requirement.Remind)
		reminded := requirement.Remind <= 0 || slices.Contains(request.Reminded, requirement.Name)
		switch {
		case requirement.Deadline > 0 && !now.Before(due):
			overdue = append(overdue, requirement)
			continue
		case !reminded && !now.Before(remindAt):
			remind = append(remind, requirement)
		case !reminded:
			later(remindAt)
		}
		if requirement.Deadline > 0 {
			later(due)
		}
	}
	return remind, overdue, next
}

// neededOf is what a request needs by the requirements, as the Publisher weighs it.
func neededOf(required []Requirement) publish.Needs {
	needs := publish.Needs{}
	for _, requirement := range required {
		needs.Requirements = append(needs.Requirements,
			publish.Requirement{Name: requirement.Name, Count: requirement.Count})
	}
	return needs
}

// giversOf returns who of people may give each requirement of the request now, by its name: who may decide about it
// for that part (see judgeBy) and did not approve it yet.
func (a *API) giversOf(
	ctx context.Context, request publish.ApprovalRequest, required []Requirement, people []addressee,
) map[string][]addressee {
	givers := map[string][]addressee{}
	for _, person := range people {
		if !person.who.Has(RoleEditor) && !a.Decides(person.who) || request.MayDecide(person.who.User) != nil {
			continue
		}
		judged := a.judgeBy(ctx, request, required, person.who)
		if judged.Err != nil {
			continue
		}
		if _, err := request.Weigh(person.who.User, judged.Needs); errors.Is(err, publish.ErrAgreedAlready) {
			continue
		}
		for _, name := range judged.Needs.As {
			givers[name] = append(givers[name], person)
		}
	}
	return givers
}

// tellDue tells of requirements of the request that came due (action: publish.ActionReminded or ActionOverdue), and
// records that: a reminder goes to who may give one of them, an overdue one to them and to whoever has one of its
// Escalate. Each person hears of those that are theirs.
func (a *API) tellDue(
	ctx context.Context, request publish.ApprovalRequest, action string, due []Requirement,
	givers map[string][]addressee, people []addressee,
) {
	theirs := map[string][]Requirement{}
	var told []addressee
	add := func(person addressee, requirement Requirement) {
		user := person.who.User
		if _, known := theirs[user]; !known {
			told = append(told, person)
		}
		if !slices.ContainsFunc(theirs[user], func(other Requirement) bool { return other.Name == requirement.Name }) {
			theirs[user] = append(theirs[user], requirement)
		}
	}
	names := make([]string, 0, len(due))
	for _, requirement := range due {
		names = append(names, requirement.Name)
		for _, person := range givers[requirement.Name] {
			add(person, requirement)
		}
		if action != publish.ActionOverdue {
			continue
		}
		for _, person := range people {
			if slices.ContainsFunc(requirement.Escalate, func(role string) bool {
				return slices.Contains(person.who.Roles, role) || slices.Contains(person.who.Groups, role)
			}) {
				add(person, requirement)
			}
		}
	}
	langs := map[string]string{}
	to := []string{}
	for _, person := range told {
		if lang, ok := a.mails(ctx, person, usersettings.MailApprovals); ok {
			langs[person.who.User] = lang
			to = append(to, person.who.User)
		}
	}
	slices.Sort(to)
	event := publish.ApprovalEvent{Request: request.ID, Action: action, By: "camus", As: names, To: to}
	if err := a.Publisher.Notice(ctx, event); err != nil {
		a.Log.ErrorContext(ctx, "recording a deadline of an approval failed: it is told at the next look",
			"request", request.ID, "action", action, "err", err)
		return
	}
	about, ok := a.aboutDue(ctx, request, event)
	if !ok {
		return
	}
	for _, person := range told {
		lang, ok := langs[person.who.User]
		if !ok {
			continue
		}
		mine := theirs[person.who.User]
		a.send(ctx, person, lang, usersettings.MailApprovals, func(lang string) (string, string) {
			params := about.params(lang, "")
			params["since"] = a.notifyTime(lang, request.At, a.locationOf(about))
			params["began"] = a.notifyText(lang, "began."+request.State, params)
			params["approvals"] = about.dueList(lang, mine, givers, action == publish.ActionOverdue)
			return a.notifyText(lang, action+".subj", params), a.notifyText(lang, action+".text", params)
		})
	}
}

// aboutDue is what the e-mails of a deadline say about the request; false where its workspace cannot be read.
func (a *API) aboutDue(
	ctx context.Context, request publish.ApprovalRequest, event publish.ApprovalEvent,
) (requestAbout, bool) {
	space, err := a.workspaceNamed(ctx, request.Workspace)
	if err != nil {
		a.Log.ErrorContext(ctx, "the workspace of a request", "request", request.ID, "err", err)
		return requestAbout{}, false
	}
	event.By = request.By // the e-mails name who submitted it
	names := map[string]string{request.By: a.displayName(ctx, request.By)}
	return requestAbout{a: a, request: &request, space: space, event: event, names: names}, true
}

// dueList lists requirements in lang, each with when it is due and, where withGivers, who may give it.
func (r requestAbout) dueList(
	lang string, due []Requirement, givers map[string][]addressee, withGivers bool,
) string {
	var out strings.Builder
	loc := r.a.locationOf(r)
	for _, requirement := range due {
		params := map[string]string{"approval": requirement.Name, "due": "", "givers": ""}
		if requirement.Name == DefaultRequirement {
			params["approval"] = r.a.notifyText(lang, "approval.default", nil)
		}
		if at := requirement.due(*r.request); !at.IsZero() {
			params["due"] = r.a.notifyText(lang, "due", map[string]string{"time": r.a.notifyTime(lang, at, loc)})
		}
		givenBy := make([]string, 0, len(givers[requirement.Name]))
		for _, person := range givers[requirement.Name] {
			givenBy = append(givenBy, cmp.Or(person.who.Name, person.who.User))
		}
		switch {
		case !withGivers:
		case len(givenBy) > 0:
			params["givers"] = r.a.notifyText(lang, "givers", map[string]string{"people": strings.Join(givenBy, ", ")})
		default:
			params["givers"] = r.a.notifyText(lang, "givers.none", nil)
		}
		out.WriteString(r.a.notifyText(lang, "due.item", params))
	}
	return out.String()
}
