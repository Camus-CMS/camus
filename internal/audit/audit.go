// Package audit tells of what changes the content, the rights or the operation of Camus, and of every sign-in: one
// Event per action, handed to a Recorder before the action takes place. What cannot be recorded does not happen: when
// the Recorder fails, the action is refused.
//
// Camus writes the events into its log (see Log). A program of its own may keep them elsewhere: one of its packages
// registers a Recorder in its init (see Register), the way a package registers a way of signing in
// (auth.RegisterProvider).
//
// Who acts, and in which request, comes with the context (see WithActor and WithRequest). Every writing request of the
// editorial API is a request of its own: it begins with ActionRequestStart, before anything happens, and ends with
// ActionRequestEnd, which tells how it went; the events in between name it. A command of the terminal (camus user,
// say) does the same with ActionCommandStart and ActionCommandEnd. What the server does by itself (a request going live
// at its time) is done by the actor Server.
//
// An event is written before what it describes. Whether that then happened is told by the end of its request or
// command: a write that fails after it was recorded leaves an event of a change that did not take place.
package audit

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"time"

	"github.com/camus-cms/camus/internal/resource"
)

// Event is an action: who did what to what, when, and how it went.
type Event struct {
	Time   time.Time `json:"time"`
	Action string    `json:"action"` // see ActionRequestStart etc.
	Actor  Actor     `json:"actor"`
	// Target is what the action is about: "path" (a file of the working tree), "workspace", "release", "request" (of
	// an approval), "user", "group", "route" (of a request) and the values of its path ("site", "name", …).
	Target map[string]string `json:"target,omitempty"`
	// Before and After are the hashes of the content before and after (see SHA256); empty where there is none.
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	// Result is how it went (ResultOK, ResultDenied, ResultFailed); empty for the start of a request or a command, and
	// for what is recorded before it happens.
	Result  string `json:"result,omitempty"`
	Request string `json:"request,omitempty"` // the request or command it happened in (see WithRequest)
	// Details: what else there is to say, as strings, numbers, booleans and lists of strings. Never a password, a token
	// or content: content is named by its hash.
	Details map[string]any `json:"details,omitempty"`
}

// Actor is who acts: a person, by the account of Camus they signed in to or the name a gateway gives, or the server
// itself (Server).
type Actor struct {
	User  string   `json:"user,omitempty"`
	Roles []string `json:"roles,omitempty"` // the roles at the time of the action
	// Via is how they signed in: "password" or the name of a provider (authz.providers) for an account of Camus,
	// "token" with an API token of one, "header" through a gateway, "dev" as the development user; ViaCommand in the
	// terminal, ViaSetup with the key of the first setup, ViaServer for the server, ViaPreviewLink with a preview link.
	Via string `json:"via,omitempty"`
	// Session names the session, never the cookie itself: the same for every request of one sign-in.
	Session string `json:"session,omitempty"`
	// Token names the API token of a script (Via "token"), never the token itself.
	Token string `json:"token,omitempty"`
	// How the person proved who they are when the session was signed in: MFA with a second factor; Methods in the words
	// of RFC 8176 ("pwd", "otp", "mfa"), as Camus or the service names them; Level the level the service names (the
	// claim acr of OpenID Connect).
	MFA     bool     `json:"mfa,omitempty"`
	Methods []string `json:"amr,omitempty"`
	Level   string   `json:"acr,omitempty"`
	IP      string   `json:"ip,omitempty"` // the address of the client
	// Agent names the assistant that made the request for the person, as they asked it to, and for a change once they
	// allowed it: AgentMerope, the help assistant of the editorial UI with the tools of the MCP server.
	Agent string `json:"agent,omitempty"`
}

// AgentMerope is the help assistant of the editorial UI (see Actor.Agent).
const AgentMerope = "merope"

// The ways of acting besides signing in (see Actor.Via).
const (
	ViaServer  = "server"  // the server itself: something at its time, the work in the background
	ViaCommand = "command" // a command of the terminal; User is the user of the operating system
	ViaSetup   = "setup"   // with the key of the first setup, which creates the first administrator
	// ViaPreviewLink: whoever has the address of a preview link, without signing in (see ActionPreviewLinkOpen)
	ViaPreviewLink = "preview_link"
)

// Server is the actor of what the server does by itself.
func Server() Actor { return Actor{Via: ViaServer} }

// The results of an action.
const (
	ResultOK     = "ok"
	ResultDenied = "denied" // refused: a missing role, a wrong password, a foreign origin, too many attempts
	ResultFailed = "failed" // it went wrong
)

// The actions. Every package that acts names its actions here, so that this list is all there is.
const (
	// A writing request of the editorial API: its start (Target: "route", the method and pattern it was routed by, and
	// the values of the pattern) before anything happens, and its end (Result; Details: "status"). A request that is
	// refused before it starts (no session, a missing role) is a start with Result ResultDenied and no end.
	ActionRequestStart = "request.start"
	ActionRequestEnd   = "request.end"
	// A command of the terminal that writes (Details: "command", its name and its arguments without what is secret),
	// and its end (Result).
	ActionCommandStart = "command.start"
	ActionCommandEnd   = "command.end"

	// The server starts (Details: "mode", "version"; "config", the record of its configuration, see config.Record;
	// "transport", the policy of its connections where a program has one, see server.RegisterTransportPolicy) and
	// stops.
	ActionServerStart = "server.start"
	ActionServerStop  = "server.stop"

	// A file of the working tree, or of a workspace (Target: "path", "workspace"), is written or deleted; Before and
	// After are the hashes of its content.
	ActionContentWrite  = "content.write"
	ActionContentDelete = "content.delete"
	// The journal of the working tree or of a workspace (Target: "path", "workspace") records a change of a file that
	// is no write of its own (see journal.Writer.Note): one carried over from a workspace with what is taken from it,
	// or one that tells who decided to keep a version over another. Before and After are the hashes of that change;
	// Details: "user", who made it, and "with", whose work it brings in.
	ActionJournalRecord = "journal.record"

	// A release is written (Target: "release"; Details: its root, parent, note, paths, workspace and the trees of its
	// variants and its search), made live (Target: "release"; Details: why, the approval, emergency, scheduled) or
	// deleted by the garbage collection.
	ActionReleaseCreate   = "release.create"
	ActionReleaseActivate = "release.activate"
	ActionReleaseDelete   = "release.delete"
	// What happens to a request of the four-eyes approval is "approval." and the action of its log (approval.submitted,
	// approval.approved, …; see publish.ApprovalEvent): Target "request" and "release".
	ActionApproval = "approval."

	// A sign-in (Target: "user", where the account exists; Result; Details: "reason" where it is refused) and a
	// sign-out, which ends the session of its actor. The session of a sign-in is that of its actor.
	ActionLogin  = "auth.login"
	ActionLogout = "auth.logout"
	// A session ends otherwise than by its sign-out (Target: "user", "session"; Details: "reason", "seen" its last
	// request): somebody ended it (ended: the actor, the person in another of their sessions or an administrator), it
	// went without a request for longer than authz.local.session_idle (idle), its time is up (expired), or its account
	// changed so that it does not go on (account: a new password, locked, deleted, a provider taken away). The server
	// finds the last three by itself (actor Server), within a minute.
	ActionSessionEnd = "auth.session.end"
	// An API token of an account is made or revoked (Target: "user", "token"; Details: "name", and of a new one "roles"
	// and "expires"). A request of a script with it has the actor Via "token" and Token its ID; a token refused is an
	// auth.login of Via "token", denied.
	ActionTokenCreate = "auth.token.create" //nolint:gosec // G101: the name of an action, no credential
	ActionTokenRevoke = "auth.token.revoke" //nolint:gosec // G101: the name of an action, no credential

	// An account or a group is created, changed or deleted (Target: "user" or "group"). Details: "changed", the fields
	// that changed, and the new value of those that grant rights (roles, groups, disabled, providers); of the others
	// (the password, the e-mail address, the name) only that they changed.
	ActionUserCreate  = "user.create"
	ActionUserUpdate  = "user.update"
	ActionUserDelete  = "user.delete"
	ActionGroupCreate = "group.create"
	ActionGroupUpdate = "group.update"
	ActionGroupDelete = "group.delete"

	// An extension or a theme is installed from a catalog into the working tree, or removed from it (Target: "kind",
	// "name"). Details of an installation: "catalog", "source" (the address of its index), "version", "sha256" (of the
	// ZIP), "key" (that signed it), "repository", "revision" and "builder" (where it was built and the key of its
	// builder, where its catalog says so; see catalog.Build) and "previous" (the version it replaces, where there was
	// one); of a removal: "version" and "catalog" (where it came from one). The files themselves are written and
	// deleted as content.write and content.delete.
	ActionPackageInstall = "package.install"
	ActionPackageRemove  = "package.remove"

	// A package installed here is switched off because its catalog withdrew it with a switch-off, or switched on again
	// (Target: "kind", "name"; see catalog.SwitchedOff). By the server, when it looked at the catalog (Actor: Via
	// ViaServer; Details of a switch-off: "catalog", "source", "version", "reason", "withdrawn"; of one that ended:
	// "catalog", "version", "lifted" true), or by an administrator (Details: "version", and "reason" where they switch
	// it on against the catalog, "again" true where they switch it off again).
	ActionPackageSwitchOff = "package.switch_off"
	ActionPackageSwitchOn  = "package.switch_on"

	// The AI service reviewed a version of a package of a catalog for an administrator (Target: "kind", "name";
	// Details: "catalog", "version", "sha256", "model", "high", "medium", "low": how many findings of each severity,
	// "dropped": how many whose citation the files do not hold). The findings lie beside the releases.
	ActionPackageReview = "package.review"

	// A preview link (see package previewlink) is made or withdrawn (Target: "site", "preview_link", its ID, and
	// "workspace" where it shows one; Details: "pages" and "folders", of a new one "expires" and "note"), and opened
	// for the first time (the same Target; Actor: Via ViaPreviewLink with the address of the client; Details:
	// "created_by", "pages", "folders"). Never the token, which is the address.
	ActionPreviewLinkCreate = "preview_link.create"
	ActionPreviewLinkDelete = "preview_link.delete"
	ActionPreviewLinkOpen   = "preview_link.open"

	// A plugin noted something else on a page (see plugin.Note), or forgot what it noted (Target: "site", "page", its
	// address, and "plugin"; Actor: the server for an event, who started an action for one; Details: "event", the
	// type of the event it answered, "by", who made its release live, "action" for an action, "state" and "before",
	// the states of the note now and before, "link", where the page is now outside Camus, and "forgotten"). Never the
	// text of the note.
	ActionPluginNote = "plugin.note"

	// An administrator grants a plugin a right, or withdraws one (Target: "plugin", its name in the configuration, and
	// "right", see plugin.RightNames). Details of a grant: "id" and "version" of the plugin, and "scope", what of the
	// right it asked for and got (the types of pages, the roles of the actions, what a channel does besides).
	ActionPluginGrant    = "plugin.grant"
	ActionPluginWithdraw = "plugin.withdraw"
)

// Recorder keeps the events. Record returns once the event is kept, or with the error why it is not: the action is
// refused then. It is called from many goroutines at once.
type Recorder interface {
	Record(ctx context.Context, event Event) error
}

// Starter is a Recorder with work of its own while a server runs (heartbeats, say). The editorial and the audit server
// start it (see Start) before they record their start; its work ends with the context of Start, or when the Recorder
// is closed (io.Closer). A command of the terminal does not start it, and records all the same.
type Starter interface {
	Recorder
	Start(ctx context.Context) error
}

// Start starts the work of rec, if it has any (see Starter). A server whose Recorder cannot start does not start.
func Start(ctx context.Context, rec Recorder) error {
	if starter, ok := rec.(Starter); ok {
		return starter.Start(ctx)
	}
	return nil
}

// TreeWatcher is a Recorder that also watches the working tree of the editorial server, to tell the changes made
// outside of Camus (Git, the disk, the database): every change Camus makes there it hears of (ActionContentWrite and
// ActionContentDelete without a workspace), so whatever else differs came from outside. The editorial server hands it
// its working tree before it starts it (see Start).
type TreeWatcher interface {
	Recorder
	WatchTree(tree resource.Driver)
}

// WatchTree hands the working tree to rec, if it watches one (see TreeWatcher).
func WatchTree(rec Recorder, tree resource.Driver) {
	if watcher, ok := rec.(TreeWatcher); ok {
		watcher.WatchTree(tree)
	}
}

// ContentKeeper is a Recorder that keeps the content of what is written as well: the journal hands it the content of
// every file it writes (Keep) before it records the write (ActionContentWrite), which names the content by its hash. So
// every state a file took can be read back, not only those a release holds. A write whose content it cannot keep is
// not made. It may be configured to keep none (KeepsContent).
type ContentKeeper interface {
	Recorder
	// KeepsContent reports whether it keeps the content of what is written.
	KeepsContent() bool
	// Keep keeps content whose SHA-256 (hex) is sum, reading it to its end, and refuses it where it has another sum.
	// Content it keeps already it need not read.
	Keep(ctx context.Context, sum string, content io.Reader) error
	// Kept opens the content kept under sum (resource.ErrNotFound: there is none).
	Kept(ctx context.Context, sum string) (io.ReadCloser, error)
}

// KeeperOf returns rec as a ContentKeeper, where it is one that keeps the content of what is written; nil otherwise.
func KeeperOf(rec Recorder) ContentKeeper {
	if keeper, ok := rec.(ContentKeeper); ok && keeper.KeepsContent() {
		return keeper
	}
	return nil
}

// Record hands the event to rec, with the time, the actor and the request of ctx where it has none of its own; nothing
// happens when rec is nil.
func Record(ctx context.Context, rec Recorder, event Event) error {
	if rec == nil {
		return nil
	}
	if event.Time.IsZero() {
		event.Time = time.Now().UTC()
	}
	if event.Actor.User == "" && event.Actor.Via == "" {
		event.Actor = ActorFrom(ctx)
	}
	if event.Request == "" {
		event.Request = RequestFrom(ctx)
	}
	return rec.Record(ctx, event)
}

// SHA256 names content by its SHA-256 (hex), as Event.Before and After do: "sha256:…"; "" for none.
func SHA256(hexSum string) string {
	if hexSum == "" {
		return ""
	}
	return "sha256:" + hexSum
}

type actorKey struct{}

type requestKey struct{}

// WithActor returns a context in which actor acts.
func WithActor(ctx context.Context, actor Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, actor)
}

// ActorFrom returns who acts in ctx; Server where nobody does.
func ActorFrom(ctx context.Context) Actor {
	if actor, ok := ctx.Value(actorKey{}).(Actor); ok {
		return actor
	}
	return Server()
}

// WithRequest returns a context of the request or command id (see NewID).
func WithRequest(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestKey{}, id)
}

// RequestFrom returns the request or command of ctx; "" outside of one.
func RequestFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestKey{}).(string)
	return id
}

// NewID returns a new ID of a request or a command: 32 random hex digits.
func NewID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails (see crypto/rand)
	return hex.EncodeToString(b)
}
