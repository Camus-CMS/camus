package visitor

import (
	"context"
	"net/http"
	"time"

	"github.com/camus-cms/camus/internal/site"
)

// Signing in with a link by e-mail (see "Visitor accounts" in docs/SITES.md): whoever enters the address of an account
// on the form ?link (below the form to sign in) gets a link to the account page of the site that signs the account in,
// valid for linkTTL and once, on every server that shares Config.Shared (see Service.spend). Its address shows a button
// that signs in, not the sign-in itself: programs that check the links of e-mails open them before the visitor does. A
// link holds while the account keeps its epoch: a new password, a lock or a sign-out everywhere ends it. A sign-in with
// a link is fresh, as one through a service is (see fresh), and from then on the account signs in by links
// (Account.Links) as well: the way an invitation or a registration is taken up without a password too (TakeUp,
// ConfirmByLinks). An account without a password asks for a link on its page as well, to sign in anew before a change.

const (
	// linkTTL is how long a link to sign in holds.
	linkTTL = 15 * time.Minute
	// viaLink is how a session signed in with a link by e-mail (see session.Via).
	viaLink = "link"
)

// SendSignInLink sends the account of the address a link that signs it in and leads on to next (a page of the site;
// "": the account), after the answer and only if there is such an account, as Forgot does (see askLink).
func (s *Service) SendSignInLink(r *http.Request, st *site.Site, email, next string) error {
	return s.askLink(r, st, email, purposeSignIn, next)
}

// LinkSignIn signs in the account a link to sign in names (token), once: it signs in by links from then on. Only who
// has the link learns that the account waits for approval (ErrPending).
func (s *Service) LinkSignIn(r *http.Request, st *site.Site, token string) (*Account, error) {
	ctx := r.Context()
	account, claims, err := s.linked(ctx, st, purposeSignIn, token)
	if err != nil {
		return nil, err
	}
	if account.Pending {
		countLogin(ctx, st.Name, loginPending)
		return nil, ErrPending
	}
	// until the link has expired, on every server alike: a minute beyond its time, as At counts whole seconds
	if !s.spend(ctx, purposeSignIn+token, time.Unix(claims.At, 0).Add(linkTTL+time.Minute)) {
		return nil, ErrLink
	}
	updated, err := s.cfg.Store.Update(ctx, st.Name, account.ID, func(a *Account) error {
		if a.Epoch != account.Epoch || a.Disabled || a.Pending { // changed meanwhile
			return ErrLink
		}
		a.Links, a.LastLogin = true, s.cfg.Now().UTC()
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.cfg.Log.InfoContext(ctx, "visitor signed in", "site", st.Name, "account", account.ID, "via", viaLink)
	countLogin(ctx, st.Name, loginSuccess)
	s.event(r, st, site.EventSignIn)
	return updated, nil
}

// TakeUp takes up the invitation a link names without a password: the account signs in by links. The new epoch ends
// the link, as a password chosen with it does (see Redeem).
func (s *Service) TakeUp(ctx context.Context, st *site.Site, token string) (*Account, error) {
	account, err := s.Link(ctx, st, purposeInvite, token)
	if err != nil {
		return nil, err
	}
	updated, err := s.cfg.Store.Update(ctx, st.Name, account.ID, func(a *Account) error {
		if a.Epoch != account.Epoch || a.Disabled { // used up meanwhile
			return ErrLink
		}
		a.Links, a.Epoch, a.LastLogin = true, a.Epoch+1, s.cfg.Now().UTC()
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.forget(st.Name, account.ID)
	s.cfg.Log.InfoContext(ctx, "visitor took up the invitation without a password", "site", st.Name,
		"account", account.ID)
	return updated, nil
}

// ConfirmByLinks makes the account of the registration a link names (see Confirm) without a password: it signs in by
// links.
func (s *Service) ConfirmByLinks(r *http.Request, st *site.Site, token string) (*Account, error) {
	claims, err := s.registered(r.Context(), st, token)
	if err != nil {
		return nil, err
	}
	return s.join(r, st, claims, Account{Links: true})
}
