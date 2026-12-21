package render

import (
	"html/template"
	"net/url"
	"strings"

	"github.com/camus-cms/camus/internal/resource"
)

// The subscriptions by e-mail of the overviews (see package visitor and "E-mail subscriptions" in docs/SITES.md): an
// article or an event overview offers one with its field subscribe, a theme links from it to where it is subscribed
// to (SubscribeTo), and a subscribe page (type "subscribe") shows the form there, with the texts of the page
// (Subscription). A site without a subscribe page has the form of the server, at subscribePath.

// TypeSubscribe is the type of a subscribe page (visitor.TypeSubscribe).
const TypeSubscribe = "subscribe"

// subscribeFunction is the form of the server for a site without a subscribe page, among the functions of the live
// server below the prefix of the site (visitor.SubscribeFunction).
const subscribeFunction = "subscribe"

// subscribeState is what a render knows of the subscriptions, shared with the embedded views.
type subscribeState struct {
	to map[string]*Subscribe
}

// Subscribe is where an overview is subscribed to (see SubscribeTo).
type Subscribe struct {
	List   string // the public address of the overview
	Link   string // a link there
	Action string // there for a form (method get) with a field list, which may have a field email as well
}

// SubscribeTo is where an overview (a model or "ref:/…") is subscribed to by e-mail; nil where it offers no
// subscription: its field subscribe is off, the site has no base_url, or the server keeps no subscriptions. It is the
// subscribe page of the site for it (see Renderer.SubscribePage), else the form of the server
// (/-/subscribe?list=…, below the prefix of the functions of the site).
//
//	{{with .Env.SubscribeTo .Model}}<a href="{{.Link}}">Subscribe by e-mail</a>{{end}}
//	{{with .Env.SubscribeTo .Element.list}}<form method="get" action="{{.Action}}">
//	  <input type="hidden" name="list" value="{{.List}}"><input type="email" name="email">…</form>{{end}}
//
// The preview of the editorial UI shows the subscribe page in the preview too; the form of the server needs the host
// of the site, so it leads there through /_camus/open/{site}/…. The audit server, which takes no subscriptions,
// leads to the live site at the public address of the site.
func (e *Env) SubscribeTo(target any) *Subscribe {
	if e.r == nil || e.r.SubscribePage == nil || e.Site.BaseURL == "" {
		return nil
	}
	overview, err := e.resolve(target)
	// the overviews of the core: the server sends their new entries (see server.offersSubscription)
	if err != nil || overview == nil || overview.Type != "article-list" && overview.Type != "event-list" ||
		overview.Fields["subscribe"] != true {
		return nil
	}
	list, ok := e.Site.PublicPath(overview.Path)
	if !ok {
		return nil
	}
	if to, ok := e.subscribe.to[list]; ok {
		return to
	}
	page, named := e.r.SubscribePage(e.Ctx, e.savedSource(), e.Site, list)
	to := &Subscribe{List: list}
	switch {
	case page == "":
		to.Action = e.serverAddress(e.Site.FunctionPath(subscribeFunction))
	case e.r.VisitorsElsewhere:
		to.Action = e.Site.URL(page)
	default:
		to.Action = e.based(page)
	}
	to.Link = to.Action
	if !named {
		to.Link += "?list=" + url.QueryEscape(list)
	}
	if e.subscribe.to == nil {
		e.subscribe.to = map[string]*Subscribe{}
	}
	e.subscribe.to[list] = to
	return to
}

// serverAddress is where a page of the server that needs the host of the site is reached (see SubscribeTo).
func (e *Env) serverAddress(address string) string {
	switch {
	case e.r.VisitorsElsewhere:
		return strings.TrimSuffix(e.Site.BaseURL, "/") + address
	case e.linkBase != "":
		return "/_camus/open/" + url.PathEscape(e.Site.Name) + address
	}
	return address
}

// savedSource is the content as it is saved: the drafts of an editor do not change where a subscription goes.
func (e *Env) savedSource() resource.Driver {
	if src := e.search.request.Source; src != nil {
		return src
	}
	return e.Source
}

// Subscription is what a subscribe page (type "subscribe") shows below its title, with the texts of the page: the form
// to subscribe, or what became of it, or what a link of an e-mail does (see visitor.SubscribePage). The form goes to
// the page itself. The full view of the type shows it:
//
//	<h1>{{.Model.Title}}</h1>{{.Env.Subscription}}
//
// It is made for the request alone (see ForRequest). Nothing on a server that takes no subscriptions (the audit server)
// and on any other page.
func (e *Env) Subscription() template.HTML {
	if e.r == nil {
		return ""
	}
	return e.visitorForm(TypeSubscribe, e.r.Subscribe)
}
