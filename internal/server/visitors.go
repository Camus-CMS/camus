package server

import (
	"context"
	"html/template"
	"log/slog"
	"net/http"
	"time"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/mailhtml"
	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/pipeline"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/visitor"
)

// newVisitors starts the accounts of the visitors when visitors.dir is set (nil otherwise, see package visitor): the
// store with its key, and the mail; the subscribe pages and the account pages of the renderer show their forms through
// them. sources tells the site of a request and the content its title and its pages for visitors come from: the
// release on the live server, the working tree on the editorial server. override, when not nil, may choose another
// site than the host does (the editorial server: the site of its cookie, see previewOverride). event, when not nil, is
// told of the forms of the visitors that were taken (visitor.Config.Event). languageHosts: the hosts of the languages
// count, as on the live server (see visitor.Config.HostLanguage).
func (b *builder) newVisitors(
	ctx context.Context, rendering content, sources pipeline.SourceProvider,
	override func(*http.Request, bool) *site.Site, event func(*http.Request, *site.Site, string), languageHosts bool,
) (*visitor.Service, error) {
	cfg, log := b.cfg, b.log
	if cfg.Visitors.Dir == "" {
		return nil, nil
	}
	bucket, err := b.stores.bucket(ctx, "visitors", cfg.Visitors.Dir, objectstore.Private)
	if err != nil {
		return nil, err
	}
	store := visitor.NewObjectStore(bucket)
	key, err := auth.LoadKeyFrom(ctx, bucket)
	if err != nil {
		return nil, err
	}
	sender, err := mailSender(cfg, log)
	if err != nil {
		return nil, err
	}
	var ttl time.Duration
	if cfg.Visitors.SessionTTL != "" {
		ttl, _ = time.ParseDuration(cfg.Visitors.SessionTTL) // checked with the configuration
	}
	var hostLanguage func(*http.Request) string
	if languageHosts {
		hostLanguage = func(r *http.Request) string {
			_, sites, err := sources.For(r)
			if err != nil || sites == nil {
				return ""
			}
			_, lang, _ := sites.ResolveLanguage(r)
			return lang
		}
	}
	visitors, err := visitor.New(visitor.Config{
		Store:          store,
		Key:            key,
		Shared:         auth.NewSharedAttempts(bucket),
		SessionTTL:     ttl,
		CookieSecure:   cfg.Visitors.CookieSecure,
		TrustForwarded: cfg.TrustForwardedHost,
		Mail:           sender,
		Log:            log,
		Site: func(r *http.Request) *site.Site {
			_, sites, err := sources.For(r)
			if err != nil || sites == nil {
				return nil
			}
			st, explicit := sites.ResolveExplicit(r)
			if override != nil {
				if chosen := override(r, explicit); chosen != nil {
					return chosen
				}
			}
			return st
		},
		HostLanguage: hostLanguage,
		Languages: func() *langpack.Set {
			src, _, err := sources.For(nil) // the release served, or the working tree
			if err != nil {
				return langpack.Builtin()
			}
			return langpack.For(context.Background(), src)
		},
		Title: func(r *http.Request, st *site.Site) string {
			if src, _, err := sources.For(r); err == nil {
				return siteTitle(r.Context(), rendering.themes, src, st)
			}
			return st.Name
		},
		Subscriptions: store,
		Entries:       store,
		Comments:      store,
		Event:         event,
		Providers:     cfg.Visitors.Providers,
		MailFrame: func(ctx context.Context, st *site.Site, lang string) mailhtml.Frame {
			// an e-mail answers no request: sources are the release or the working tree, the same for every one
			src, _, err := sources.For(nil)
			if err != nil {
				return mailhtml.Frame{}
			}
			return mailFrame(ctx, rendering.themes, src, st, lang)
		},
		Offer: func(r *http.Request, st *site.Site) visitor.Offer {
			src, _, err := sources.For(r)
			if err != nil {
				return visitor.Offer{}
			}
			found, err := rendering.offers.of(r.Context(), src, st)
			if err != nil {
				log.ErrorContext(r.Context(), "the pages of the site for its visitors could not be read",
					"site", st.Name, "err", err)
			}
			return found
		},
	})
	if err != nil {
		return nil, err
	}
	// a subscribe page shows the form, with its texts, and what became of it; an account page the forms of the
	// accounts; a form page the state of its fields, or that it was taken
	page := func(q render.FormRequest) visitor.PageRequest {
		return visitor.PageRequest{
			Path: q.Path, Link: q.Link, Action: q.Action, Elsewhere: q.Elsewhere, Lang: q.Lang, Title: q.Title,
			Fields: q.Fields, IDs: q.IDs,
		}
	}
	rendering.renderer.Subscribe = func(q render.FormRequest) (template.HTML, int) {
		return visitors.SubscribePage(q.R, q.Site, page(q))
	}
	rendering.renderer.Account = func(q render.FormRequest) (template.HTML, int) {
		return visitors.AccountPage(q.R, q.Site, page(q))
	}
	rendering.renderer.Form = func(q render.FormRequest) render.FormView {
		return formView(visitors.FormPage(q.R, q.Site, page(q)))
	}
	return visitors, nil
}

// commentsOf is what puts the comments into the pages of the live server: its visitors, if it has them.
func commentsOf(visitors *visitor.Service) pipeline.Comments {
	if visitors == nil {
		return nil
	}
	return visitors
}

// mailFrame is the frame of the e-mails of a site in a language: templates/mail.gohtml of the theme the content of src
// gives it (nil: the built-in frame), with the settings of the site in that language, as its pages get them.
func mailFrame(ctx context.Context, themes *theme.Manager, src resource.Driver, st *site.Site, lang string,
) mailhtml.Frame {
	resolved, err := themes.Resolve(ctx, src, st)
	if err != nil {
		return mailhtml.Frame{}
	}
	texts := schema.NewRegistry(
		theme.TextSources(langpack.For(ctx, src).Source(), resolved.Theme, resolved.Extensions)...)
	return mailhtml.Frame{Template: resolved.Theme.Mail(), Settings: resolved.SettingsIn(lang, texts.Translate)}
}

// mailSender sends through the mail server of mail.smtp, or writes to the log when there is none.
func mailSender(cfg *config.Config, log *slog.Logger) (mail.Sender, error) {
	smtp := cfg.Mail.SMTP
	if smtp.Host == "" {
		log.Warn("mail.smtp.host is not set: e-mails go to the log instead of being sent, the links in them included")
		return mail.Log{Log: log}, nil
	}
	password, err := config.Secret("mail.smtp.password", smtp.PasswordEnv, smtp.PasswordFile)
	if err != nil {
		return nil, err
	}
	return mail.NewSMTP(mail.Config{
		From: cfg.Mail.From, Host: smtp.Host, Port: smtp.Port, Username: smtp.Username, Password: password,
		TLS: smtp.TLS, Log: log,
	})
}

// formView is what a form page shows, for the templates (see render.Env.Form).
func formView(view visitor.FormView) render.FormView {
	out := render.FormView{
		Sent: view.Sent, Full: view.Full, Confirm: view.Confirm, Button: view.Button, Notice: view.Notice,
		Error: view.Error, Open: view.Open, Close: view.Close,
		Status: view.Status, Fields: make([]render.FormField, len(view.Fields)),
	}
	for i, field := range view.Fields {
		out.Fields[i] = render.FormField{ID: field.ID, Name: field.Name, Values: field.Values, Problem: field.Problem}
	}
	return out
}
