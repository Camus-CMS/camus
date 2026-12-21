package auth

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
)

// What the user management tells the audit (see package audit): every change of an account or a group, before it is
// written (recordChanges, from Store.mutate), and every sign-in and sign-out (Service).

// recordChanges tells rec of what changes from before to after: the accounts and groups created, changed and deleted,
// the API tokens made and revoked. Only what grants rights or signs people in counts as a change; the time of the last
// sign-in or the last request of a token does not.
func recordChanges(ctx context.Context, rec audit.Recorder, before, after *state) error {
	if rec == nil {
		return nil
	}
	var events []audit.Event
	for _, user := range after.users {
		if old := userByID(before, user.ID); old == nil {
			events = append(events, audit.Event{
				Action: audit.ActionUserCreate, Target: map[string]string{"user": user.Username},
				Details: userDetails(user, nil),
			})
		} else {
			if changed := userChanges(old, user); len(changed) > 0 {
				events = append(events, audit.Event{
					Action: audit.ActionUserUpdate, Target: map[string]string{"user": user.Username},
					Details: userDetails(user, changed),
				})
			}
			events = append(events, tokenChanges(old, user)...)
		}
	}
	for _, user := range before.users {
		if userByID(after, user.ID) == nil {
			events = append(events, audit.Event{
				Action: audit.ActionUserDelete, Target: map[string]string{"user": user.Username},
			})
		}
	}
	for _, group := range after.groups {
		if old := before.group(group.Name); old == nil {
			events = append(events, audit.Event{
				Action: audit.ActionGroupCreate, Target: map[string]string{"group": group.Name},
				Details: map[string]any{"roles": nonNil(group.Roles)},
			})
		} else if changed := groupChanges(old, group); len(changed) > 0 {
			events = append(events, audit.Event{
				Action: audit.ActionGroupUpdate, Target: map[string]string{"group": group.Name},
				Details: map[string]any{"changed": changed, "roles": nonNil(group.Roles)},
			})
		}
	}
	for _, group := range before.groups {
		if after.group(group.Name) == nil {
			events = append(events, audit.Event{
				Action: audit.ActionGroupDelete, Target: map[string]string{"group": group.Name},
			})
		}
	}
	for _, event := range events {
		if err := audit.Record(ctx, rec, event); err != nil {
			return fmt.Errorf("audit: %w", err)
		}
	}
	return nil
}

// tokenChanges are the events of the API tokens made (in user) and revoked (in old). Those of an account created or
// deleted are in its event: it has none at first, and takes them along.
func tokenChanges(old, user *User) []audit.Event {
	var events []audit.Event
	target := func(token Token) map[string]string {
		return map[string]string{"user": user.Username, "token": token.ID}
	}
	for _, token := range user.Tokens {
		if !slices.ContainsFunc(old.Tokens, func(t Token) bool { return t.ID == token.ID }) {
			details := map[string]any{
				"name": token.Name, "roles": token.Roles, "expires": token.Expires.UTC().Format(time.RFC3339),
			}
			if token.ReadOnly {
				details["read_only"] = true
			}
			if len(token.Sites) > 0 {
				details["sites"] = token.Sites
			}
			if client := token.Client; client != nil { // an agent connected through OAuth
				details["client"] = map[string]any{
					"name": client.Name, "redirect": client.Redirect, "document": client.Document,
				}
			}
			events = append(events, audit.Event{
				Action: audit.ActionTokenCreate, Target: target(token), Details: details,
			})
		}
	}
	for _, token := range old.Tokens {
		if !slices.ContainsFunc(user.Tokens, func(t Token) bool { return t.ID == token.ID }) {
			events = append(events, audit.Event{
				Action: audit.ActionTokenRevoke, Target: target(token), Details: map[string]any{"name": token.Name},
			})
		}
	}
	return events
}

func userByID(st *state, id string) *User {
	for _, user := range st.users {
		if user.ID == id {
			return user
		}
	}
	return nil
}

// userChanges names the fields that changed from old to user, in the words of audit.ActionUserUpdate: "password_hash"
// (a new password, a reset, or a stronger hash of the same one), "second_factor" (an app set up or taken away),
// "recovery_codes" (one used, or new ones), "passkeys" (one added or taken away), "epoch" (older sessions end),
// "providers" and "identities" (a link to a provider made or taken away), "claimed" (the groups of a provider).
func userChanges(old, user *User) []string {
	var changed []string
	for _, field := range []struct {
		name string
		same bool
	}{
		{"username", old.Username == user.Username},
		{"display_name", old.DisplayName == user.DisplayName},
		{"email", old.Email == user.Email},
		{"roles", slices.Equal(old.Roles, user.Roles)},
		{"groups", slices.Equal(old.Groups, user.Groups)},
		{"claimed", slices.Equal(old.Claimed, user.Claimed)},
		{"providers", slices.Equal(providerNames(old), providerNames(user))},
		{"identities", slices.Equal(old.Identities, user.Identities)},
		{"password_hash", old.PasswordHash == user.PasswordHash},
		{"second_factor", sameSecondFactor(old.SecondFactor, user.SecondFactor)},
		{"recovery_codes", recoveryCodesOf(old) == recoveryCodesOf(user)},
		{"passkeys", slices.Equal(passkeyIDs(old), passkeyIDs(user))},
		{"disabled", old.Disabled == user.Disabled},
		{"must_change_password", old.MustChangePassword == user.MustChangePassword},
		{"epoch", old.Epoch == user.Epoch},
	} {
		if !field.same {
			changed = append(changed, field.name)
		}
	}
	return changed
}

// userDetails are the details of an event of the account: what grants it rights and how it signs in, as it is now, and
// what changed (nil: it was created). Of the password only whether there is one; of the e-mail address and the name
// nothing.
func userDetails(user *User, changed []string) map[string]any {
	details := map[string]any{
		"roles":     nonNil(user.Roles),
		"groups":    nonNil(user.Groups),
		"providers": nonNil(providerNames(user)),
		"password":  user.HasPassword(),
	}
	if user.SecondFactor != nil {
		details["second_factor"] = true
		details["recovery_codes"] = len(user.SecondFactor.RecoveryCodes)
	}
	if len(user.Passkeys) > 0 {
		synced := 0
		for _, key := range user.Passkeys {
			if key.Synced {
				synced++
			}
		}
		details["passkeys"] = len(user.Passkeys)
		details["synced_passkeys"] = synced
	}
	if len(user.Claimed) > 0 {
		var claimed []string
		for _, claim := range user.Claimed {
			claimed = append(claimed, claim.Group+"@"+claim.Provider)
		}
		details["claimed"] = claimed
	}
	if user.Disabled {
		details["disabled"] = true
	}
	if user.MustChangePassword {
		details["must_change_password"] = true
	}
	if changed != nil {
		details["changed"] = changed
	}
	return details
}

// sameSecondFactor says whether two accounts have the same app; the step of the last code used does not count.
func sameSecondFactor(old, second *SecondFactor) bool {
	if old == nil || second == nil {
		return old == second
	}
	return old.Secret == second.Secret
}

// passkeyIDs are the IDs of the passkeys of the account; when one was used last does not count.
func passkeyIDs(user *User) []string {
	ids := make([]string, 0, len(user.Passkeys))
	for _, key := range user.Passkeys {
		ids = append(ids, key.ID)
	}
	return ids
}

// recoveryCodesOf counts the recovery codes the account has not used.
func recoveryCodesOf(user *User) int {
	if user.SecondFactor == nil {
		return 0
	}
	return len(user.SecondFactor.RecoveryCodes)
}

// providerNames names the providers an account may sign in through, those whose first sign-in it waits for too.
func providerNames(user *User) []string {
	var names []string
	for _, id := range user.Identities {
		names = append(names, id.Provider)
	}
	return names
}

func groupChanges(old, group *Group) []string {
	var changed []string
	if old.Title != group.Title {
		changed = append(changed, "title")
	}
	if old.Description != group.Description {
		changed = append(changed, "description")
	}
	if !slices.Equal(old.Roles, group.Roles) {
		changed = append(changed, "roles")
	}
	return changed
}

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

// The reasons a sign-in is refused (Details "reason" of audit.ActionLogin).
const (
	refusedThrottled  = "throttled"      // too many attempts
	refusedUnknown    = "unknown_user"   // no account of the name, which is not recorded: it may be a password
	refusedLocked     = "locked"         // the account is locked
	refusedNoPassword = "no_password"    // the account signs in through a provider only
	refusedPassword   = "wrong_password" // the password is wrong
	refusedTooLong    = "too_long"       // a password longer than any can be
	refusedNotInvited = "not_invited"    // a provider signed in a person no account waits for
	refusedCode       = "wrong_code"     // the code of the app (or the recovery code) is wrong
	// the passkey is no account's, or its answer is wrong
	refusedPasskey = "wrong_passkey"
	// the counter of signatures of the passkey went back: it may have been copied
	refusedPasskeyCopied = "copied_passkey"
	// the account needs a second factor, and the sign-in through a provider had none
	refusedNoSecondFactor = "no_second_factor"
)

// actorOf is who makes the request r as the audit names them, signed in as who (nil: nobody yet) through via.
func (s *Service) actorOf(r *http.Request, who *authz.Principal, via string) audit.Actor {
	actor := audit.Actor{Via: via, IP: ClientIP(r, s.trustForwarded)}
	if who != nil {
		actor.User, actor.Roles, actor.Session, actor.Token = who.User, who.Roles, who.Session, who.Token
		actor.MFA, actor.Methods, actor.Level = who.Factors.MFA, who.Factors.Methods, who.Factors.Level
		if who.Via != "" {
			actor.Via = who.Via
		}
	}
	return actor
}

// refused records a sign-in through via that was refused (result audit.ResultDenied) or failed (ResultFailed), for the
// reason; account names the account it was for, where there is one. The sign-in did not happen, so an event that cannot
// be recorded only goes into the log.
func (s *Service) refused(r *http.Request, via, result, reason, account string) {
	event := audit.Event{
		Action: audit.ActionLogin, Actor: s.actorOf(r, nil, via), Result: result,
		Details: map[string]any{"reason": reason},
	}
	if account != "" {
		event.Target = map[string]string{"user": account}
	}
	if err := audit.Record(r.Context(), s.audit, event); err != nil {
		s.log.ErrorContext(r.Context(), "audit: a refused sign-in could not be recorded", "via", via, "err", err)
	}
}

// startSession signs the account in through via with the factors: it records the sign-in (audit.ActionLogin), then
// gives the browser its session. renewal says why somebody signed in already gets a new session ("" for a sign-in),
// which keeps the factors of the session before. A sign-in without a second factor where the account needs one does
// not happen (ErrNoSecondFactor), nor one that cannot be recorded: the error says why, and the browser gets no session.
func (s *Service) startSession(
	w http.ResponseWriter, r *http.Request, user *User, via string, factors authz.Factors, renewal string,
) error {
	if renewal == "" && factors.Strength() < s.needs(user, via) {
		return ErrNoSecondFactor
	}
	value, exp := s.Sessions.begin(user, via, factors)
	_, roles := s.Memberships(user)
	actor := s.actorOf(r, &authz.Principal{
		User: user.Username, Roles: roles, Via: via, Session: SessionID(value), Factors: factors,
	}, via)
	event := audit.Event{
		Action: audit.ActionLogin, Actor: actor, Target: map[string]string{"user": user.Username},
		Result: audit.ResultOK,
	}
	if renewal != "" {
		event.Details = map[string]any{"renewal": renewal}
	}
	if err := audit.Record(r.Context(), s.audit, event); err != nil {
		s.log.ErrorContext(r.Context(), "audit: the sign-in could not be recorded, so it does not happen",
			"user", user.Username, "via", via, "err", err)
		return fmt.Errorf("audit: %w", err)
	}
	return s.give(w, r, user, via, factors, value, exp)
}

// give puts the session of the cookie value (see Sessions.begin) into the list of the sessions and gives the browser
// its cookie; a session that cannot be put into the list does not begin.
func (s *Service) give(
	w http.ResponseWriter, r *http.Request, user *User, via string, factors authz.Factors, value string, exp time.Time,
) error {
	now, ip := s.now().Truncate(time.Second), ClientIP(r, s.trustForwarded)
	agent := r.UserAgent()
	if len(agent) > maxAgent {
		agent = strings.ToValidUTF8(agent[:maxAgent], "")
	}
	if err := s.sessions.add(Session{
		ID: SessionID(value), User: user.ID, Epoch: user.Epoch, Via: via,
		MFA: factors.MFA, Methods: factors.Methods, Level: factors.Level,
		Started: now, Expires: exp, Seen: now, SeenIP: ip, IP: ip, Agent: agent,
	}); err != nil {
		s.log.ErrorContext(r.Context(), "the session could not be put into the list, so it does not begin",
			"user", user.Username, "via", via, "err", err)
		return fmt.Errorf("sessions: %w", err)
	}
	s.Sessions.set(w, r, user, value, exp)
	return nil
}

// failUnrecorded answers a request whose sign-in could not be recorded (see startSession).
func failUnrecorded(w http.ResponseWriter) {
	fail(w, http.StatusServiceUnavailable, "The sign-in cannot be recorded right now. Please try again later.")
}
