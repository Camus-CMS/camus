package pipeline

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/camus-cms/camus/internal/draft"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/site"
)

// The query of the pages of a site (see render.Query) is one of the functions of the live and the editorial server,
// below the prefix of the site (/-/pages.json), but its answer is made as the list of a page is: the phases find who
// asks and what they may see (Authz, Sight, Offline), Render makes the answer, and the dispatcher sends it with the
// caching headers that fit, shortened by the next change of what it holds. The cache of the rendered pages does not
// keep it, since a query may ask for anything; a browser or a CDN may, as long as the headers say. On the editorial
// server it asks the pages as they are saved, in the workspace of the one who asks, with their drafts if they ask.

// QueryFunction is where the query of the pages lies among the functions of the live and the editorial server, below
// the prefix of a site (see site.Site.FunctionPath).
const QueryFunction = "pages.json"

type queryKey struct{}

// Query is the handler of the query of the pages among the functions of a server (see QueryFunction): it gives the
// request back its address on the host and lets the engine answer it, as a request of the kind KindQuery.
func (e *Engine) Query() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inner := r.Clone(context.WithValue(r.Context(), queryKey{}, true))
		inner.URL.Path, inner.URL.RawPath = site.PublicPath(r), ""
		e.ServeHTTP(w, inner)
	})
}

// isQuery says whether a request is the query of the pages (see Engine.Query).
func isQuery(r *http.Request) bool {
	asked, _ := r.Context().Value(queryKey{}).(bool)
	return asked
}

// query makes the answer to the query of the pages (see render.Env.Query) for the one who asks, in the language of the
// hosts the request came to.
func (rn *Render) query(reqCtx *Context) error {
	query, err := render.ParseQuery(reqCtx.R.URL.Query())
	if err == nil {
		err = onLanguageHost(reqCtx, &query)
	}
	if err != nil {
		return refused(err)
	}
	env, err := rn.Renderer.NewEnv(reqCtx.R.Context(), reqCtx.Source, reqCtx.Site)
	if err != nil {
		return Errorf(http.StatusInternalServerError, "theme error: %v", err)
	}
	if reqCtx.ShowDraft && rn.Drafts != nil && reqCtx.Principal.Has("editor") && reqCtx.Principal.User != "" {
		// on the editorial server, with camus-draft=on: the drafts of the one who asks over what is saved, as the plain
		// preview of the form editor shows them; the theme and the settings of the site stay as saved
		env.Source = &draft.Overlay{Driver: reqCtx.Source, Drafts: rn.Drafts, User: reqCtx.Principal.User}
	}
	if err := setTranslations(reqCtx, env); err != nil {
		return err
	}
	env.SetRequest(reqCtx.Now, reqCtx.Path, 1)
	env.SetLinkBase(reqCtx.LinkBase)
	setHost(reqCtx, env)
	env.SetViewer(viewer(reqCtx))
	env.SetUnseen(reqCtx.unseen)
	env.SetOffline(offlineOf(reqCtx))
	out, err := env.Query(query, reqCtx.LinkBase+reqCtx.Path)
	if errors.Is(err, render.ErrBadQuery) {
		return refused(err)
	}
	if err != nil {
		return err
	}
	out.Private = env.Private()
	if vu := env.ValidUntil(); !vu.IsZero() {
		out.ValidUntil = vu.Unix()
	}
	reqCtx.Out = out
	return nil
}

// onLanguageHost makes a query on the hosts of a further language one of the pages of that language (see
// Context.HostLanguage): its folder lies in the folder of the language, as its address there is without it.
func onLanguageHost(reqCtx *Context, query *render.Query) error {
	lang := reqCtx.HostLanguage
	if lang == "" {
		return nil
	}
	if query.Lang != "" && query.Lang != lang {
		return fmt.Errorf("%w: these hosts serve the pages in %q", render.ErrBadQuery, lang)
	}
	query.Lang = lang
	if query.Below != "" {
		query.Below = reqCtx.Site.HostPath(lang, query.Below)
	}
	return nil
}

// refused answers a query that cannot be answered as it is asked: 400, with what is wrong, which a frontend on another
// origin may read as well (see Dispatcher.write).
func refused(err error) error {
	answer := Errorf(http.StatusBadRequest, "%s", err.Error())
	answer.Header = http.Header{"Access-Control-Allow-Origin": {"*"}}
	return answer
}
