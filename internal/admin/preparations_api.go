package admin

import (
	"context"
	"net/http"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/publish"
)

// Releases being prepared (see publish/prepare.go): a publish, a submission and an approval answer once the image
// variants of their release are made, or after PublishWait, while the rest goes on in the background. The editorial UI
// asks here how far it came.

// publishAnswer is how long the answer to a request that makes a release may take besides PublishWait: the release
// reads and writes every file changed, which takes minutes for a large site or on slow storage (a share in the
// network, a bucket far away), while the server writes every other answer within 30 seconds (WriteTimeout, see
// app.newHTTPServer). The release is made either way; cut off, its answer was lost, and the editor saw an error for a
// publish that went live.
const publishAnswer = 15 * time.Minute

// allowPublish lets the answer to a request that makes a release, or waits for one, take as long as that may.
func (a *API) allowPublish(w http.ResponseWriter) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(publishAnswer + a.PublishWait))
}

func (a *API) registerPreparations(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/preparations", a.needDecider(a.preparations))
	mux.HandleFunc("GET /_camus/api/preparations/{id}", a.needDecider(a.preparation))
}

// preparations lists the preparations that wait or run, in their order, after those that finished since the server
// started: those of the releases who sees (see seenRelease).
func (a *API) preparations(w http.ResponseWriter, _ *http.Request, who *authz.Principal) {
	all := a.Publisher.Preparations()
	out := make([]publish.PreparationStatus, 0, len(all))
	for _, status := range all {
		if _, _, ok := a.seenRelease(who, status.Paths); ok {
			out = append(out, status)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// preparation says how far the preparation of a release has come.
// preparation is the state of the preparation of a release, as for one that is not there where who does not see the
// release (see seenRelease).
func (a *API) preparation(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	status, ok := a.Publisher.Preparation(r.PathValue("id"))
	if ok {
		_, _, ok = a.seenRelease(who, status.Paths)
	}
	if !ok {
		a.fail(w, r, publish.ErrPreparationNotFound)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// waitPrepared waits for the preparation of the release id, at most PublishWait (none: until it is done). prepared is
// false while it goes on in the background.
func (a *API) waitPrepared(r *http.Request, id string) (release *publish.Release, prepared bool, err error) {
	ctx := r.Context()
	if a.PublishWait > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, a.PublishWait)
		defer cancel()
	}
	release, err = a.Publisher.Wait(ctx, id)
	if err != nil && ctx.Err() != nil && r.Context().Err() == nil {
		return nil, false, nil
	}
	return release, err == nil, err
}
