package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/usersettings"
)

// The settings each person chooses for the UI for themselves (package usersettings): GET /_camus/api/me returns them,
// PATCH /_camus/api/me/settings changes them ({"theme": "system"|"light"|"dark", "language": "en"|"de"|"",
// "start_site": <site>|"", "start_view": "dashboard"|"changes"|"content"|"media"|"tasks"|"extensions"|"releases",
// "keep_drafts": true|false, "mail_off": {"approvals", "decisions", "tasks", "catalog", "overwritten", "comments":
// true|false}, "mail_digest": {the same kinds: true to collect them in one e-mail a day}, "digest_at": "07:00",
// "digest_zone": "Europe/Berlin"|""}; what is left out stays). Like /me they need no role: whoever is signed in may
// choose for themselves, also before a password change.

func (a *API) registerUserSettings(mux *http.ServeMux) {
	mux.HandleFunc("PATCH /_camus/api/me/settings", a.changeUserSettings)
}

// userSettings returns the settings of the signed-in user, the defaults where none are kept (or they cannot be read:
// the UI still works).
func (a *API) userSettings(r *http.Request, who *authz.Principal) usersettings.Settings {
	if a.UserSettings == nil {
		return usersettings.Defaults()
	}
	settings, err := a.UserSettings.Get(r.Context(), who.User)
	if err != nil {
		a.Log.ErrorContext(r.Context(), "reading the user settings failed", "user", who.User, "err", err)
		return usersettings.Defaults()
	}
	return settings
}

func (a *API) changeUserSettings(w http.ResponseWriter, r *http.Request) {
	if !a.sameOrigin(r) {
		writeErr(w, http.StatusForbidden, errors.New("cross-origin request refused"))
		return
	}
	who := a.Policy.Authenticate(r)
	if who == nil {
		writeErr(w, http.StatusUnauthorized, authz.ErrUnauthenticated)
		return
	}
	if who.ReadOnly {
		writeErr(w, http.StatusForbidden, authz.ErrReadOnly)
		return
	}
	if a.UserSettings == nil {
		writeErr(w, http.StatusNotFound, errors.New("this server keeps no user settings"))
		return
	}
	var up usersettings.Update
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields() // a setting this server does not know is a mistake, not something to drop silently
	if err := dec.Decode(&up); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	if up.StartSite != nil && *up.StartSite != "" && (!a.hasSite(*up.StartSite) || !a.admitsSite(who, *up.StartSite)) {
		writeErr(
			w,
			http.StatusUnprocessableEntity,
			fmt.Errorf("%w: there is no site %q", usersettings.ErrInvalid, *up.StartSite),
		)
		return
	}
	if up.Language != nil && *up.Language != "" && a.languages().Pack(*up.Language) == nil {
		writeErr(w, http.StatusUnprocessableEntity,
			fmt.Errorf("%w: the UI does not speak %q", usersettings.ErrInvalid, *up.Language))
		return
	}
	settings, err := a.UserSettings.Change(r.Context(), who.User, up)
	switch {
	case errors.Is(err, usersettings.ErrInvalid):
		writeErr(w, http.StatusUnprocessableEntity, err)
	case err != nil:
		a.Log.ErrorContext(r.Context(), "saving the user settings failed", "user", who.User, "err", err)
		writeErr(w, http.StatusInternalServerError, errors.New("internal server error"))
	default:
		writeJSON(w, http.StatusOK, settings)
	}
}

func (a *API) hasSite(name string) bool {
	for _, contentSite := range a.sites().Sites() {
		if contentSite.Name == name {
			return true
		}
	}
	return false
}
