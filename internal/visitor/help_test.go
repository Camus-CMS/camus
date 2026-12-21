package visitor

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/camus-cms/camus/internal/site"
)

// A publisher takes a passkey whose device is lost and a person at a service connected by mistake away from an
// account: every session of the account ends, the passkey and the person sign it in no more, and the password still
// does. The last way may go as well: the account counts as invited again, and a new invitation lets the visitor in.
func TestAPublisherTakesAWayToSignInAway(t *testing.T) {
	fx := newFixture(t)
	idp := fx.withService(site.RegistrationOpen)
	demo, ctx := fx.sites["demo.example"], t.Context()
	session := fx.signedIn("ada@example.org", "Ada")
	key := device(t, true)
	if _, w := fx.addPasskey(key, "iPhone", "a good password", session); w.Code != http.StatusOK {
		t.Fatalf("adding the passkey: %d\n%s", w.Code, w.Body)
	}
	ada := fx.account("ada@example.org")
	if _, err := fx.store.Update(ctx, "demo", ada.ID, func(account *Account) error {
		account.Identities = append(account.Identities, Identity{Provider: "sso", Subject: "jemand-anders"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	taken, err := fx.service.TakePasskey(ctx, "rosa", demo, ada.ID, key.ID())
	if err != nil || len(taken.Passkeys) != 0 || len(taken.Identities) != 1 || taken.Epoch != ada.Epoch+1 {
		t.Fatalf("taking the passkey: %v %+v", err, taken)
	}
	if fx.principal("demo.example", session) != nil {
		t.Error("the session lasts after the passkey went")
	}
	if _, w := fx.passkeySignIn(key); cookie(w, cookieName) != nil {
		t.Error("the passkey still signs in")
	}
	if _, err := fx.service.TakePasskey(ctx, "rosa", demo, ada.ID, key.ID()); !errors.Is(err, ErrNoWay) {
		t.Errorf("a passkey taken already: %v", err)
	}

	idp.SignIn(map[string]any{"sub": "jemand-anders", "email": "jemand@example.com", "email_verified": true})
	if w := fx.through("demo.example", ""); cookie(w, cookieName) == nil {
		t.Fatalf("the person connected by mistake does not sign in before: %d %v", w.Code, w.Header())
	}
	if _, err := fx.service.TakeService(ctx, "rosa", demo, ada.ID, "sso"); err != nil {
		t.Fatal(err)
	}
	// the site lets visitors register: the person gets an account of their own
	if w := fx.through("demo.example", ""); cookie(w, cookieName) != nil &&
		fx.principal("demo.example", cookie(w, cookieName))[0] == "Ada" {
		t.Error("the person connected by mistake still signs in as Ada")
	}
	if _, err := fx.service.TakeService(ctx, "rosa", demo, ada.ID, "sso"); !errors.Is(err, ErrNoWay) {
		t.Errorf("a service taken already: %v", err)
	}
	signin := fx.act("demo.example", doSignin,
		url.Values{"email": {"ada@example.org"}, "password": {"a good password"}})
	if cookie(signin, cookieName) == nil {
		t.Errorf("the password does not sign in any more: %d\n%s", signin.Code, signin.Body)
	}

	// the only way: the account counts as invited again, and a new invitation lets the visitor choose
	idp.SignIn(map[string]any{"sub": "bea-1", "email": "bea@example.org", "email_verified": true})
	fx.through("demo.example", "")
	bea := fx.account("bea@example.org")
	if taken, err := fx.service.TakeService(ctx, "rosa", demo, bea.ID, "sso"); err != nil || taken.SignsIn() {
		t.Fatalf("taking the only way: %v %+v", err, taken)
	}
	again := httptest.NewRequest("POST", "https://editorial.example/_camus/api/sites/demo/visitors/"+bea.ID+"/invitation",
		nil)
	if _, err := fx.service.Reinvite(again, "rosa", demo, bea.ID); err != nil {
		t.Errorf("inviting again: %v", err)
	}
	fx.token("welcome")
	fx.addressless("a publisher took a way to sign in away from a visitor")
}
