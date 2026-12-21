package visitor

import (
	"context"
	"errors"
	"net/http"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/telemetry"
)

// What the accounts of the visitors and the subscriptions tell (see package telemetry): the forms to register, to
// subscribe, for a new password and for a link to sign in by what came of them, which shows what the protection
// against programs turns away; the sign-ins; and from the announcer, on the editorial server, the subscriptions and the
// outbox (see Announcer.Run).
// The e-mails count in package mail (camus.mail.messages), by the kinds below.
var (
	meter = otel.Meter("github.com/camus-cms/camus/internal/visitor")

	forms = telemetry.Must(meter.Int64Counter("camus.visitor.forms",
		metric.WithUnit("{form}"),
		metric.WithDescription("Forms of the visitors sent, by site, form (register, subscribe, forgot, link, "+
			"through, form: a form page) and result (accepted; bot, expired, noscript: the protection against "+
			"programs turned it away; throttled: too many from the address of the request; limited: too many to "+
			"the address in the form, answered as if taken; invalid: no e-mail address, or a field of a form page "+
			"not filled in as it should be).")))
	logins = telemetry.Must(meter.Int64Counter("camus.visitor.logins",
		metric.WithUnit("{login}"),
		metric.WithDescription("Sign-ins of visitors, by site and result (success, failed, throttled, pending: the "+
			"right password of an account that waits for approval).")))
	subscriptionCount = telemetry.Must(meter.Int64ObservableGauge("camus.subscriptions",
		metric.WithUnit("{subscription}"),
		metric.WithDescription("Subscriptions of the overviews by e-mail, by site and rhythm (soon, weekly); an "+
			"address on two overviews counts twice. From the editorial server, as of its last look at the overviews.")))
	failedIssueCount = telemetry.Must(meter.Int64ObservableGauge("camus.newsletter.failed",
		metric.WithUnit("{article}"),
		metric.WithDescription("Articles of newsletters whose e-mail cannot be made (a page that fails to render), by "+
			"site: they wait, and are tried again at every look. From the editorial server, as of its last look at "+
			"the overviews.")))
	queuedCount = telemetry.Must(meter.Int64ObservableGauge("camus.announcements.queued",
		metric.WithUnit("{announcement}"),
		metric.WithDescription("E-mails of new entries in the outbox, not yet sent to all their subscribers.")))
	queuedAge = telemetry.Must(meter.Float64ObservableGauge("camus.announcements.age",
		metric.WithUnit("s"),
		metric.WithDescription("How long the oldest e-mail of new entries has been in the outbox; 0 when it is "+
			"empty.")))
)

// The forms (camus.visitor.form) and what came of them (camus.visitor.result).
const (
	formRegister  = "register"
	formSubscribe = "subscribe"
	formForgot    = "forgot"
	formLink      = "link"    // to ask for a link that signs in
	formThrough   = "through" // a link that confirms the address a service gave (see through.go)
	formForm      = "form"    // a form page (see formpage.go)

	formAccepted  = "accepted"
	formBot       = "bot"
	formExpired   = "expired"
	formNoScript  = "noscript"
	formThrottled = "throttled"
	formLimited   = "limited"
	formInvalid   = "invalid"
	formFull      = "full"    // a form page with as many entries as its limit
	formPending   = "pending" // an entry that waits for its address to confirm it
)

// What came of a sign-in (camus.visitor.result).
const (
	loginSuccess   = "success"
	loginFailed    = "failed"
	loginThrottled = "throttled"
	loginPending   = "pending"
)

// The kinds of the e-mails (mail.Message.Kind).
const (
	mailInvitation   = "invitation"
	mailRegistration = "registration" // the link to register, or that the address has an account already
	mailApproval     = "approval"
	mailNotification = "notification" // to the addresses that hear of every registration
	mailPassword     = "password"
	mailSignIn       = "signin"  // a link that signs in
	mailThrough      = "through" // a link that confirms the address a service gave
	mailAddress      = "address" // the link for a new address, and the message to the old one
	mailSubscription = "subscription"
	mailAnnouncement = "announcement"
	mailNewsletter   = "newsletter"   // an entry of a newsletter, whole (see Feed.Newsletter)
	mailTest         = "test"         // a sample an editor sends to themselves (see SendTest)
	mailForm         = "form"         // an entry of a form page, to the addresses the page names (see formpage.go)
	mailFormCopy     = "form-copy"    // and its copy to whoever sent it
	mailFormConfirm  = "form-confirm" // the link to confirm an entry, to the address in the form
)

// countForm counts a form of a site with what came of it.
func countForm(ctx context.Context, siteName, form, result string) {
	forms.Add(ctx, 1, metric.WithAttributes(attribute.String("camus.site", siteName),
		attribute.String("camus.visitor.form", form), attribute.String("camus.visitor.result", result)))
}

// countTurnedAway counts a form the protection against programs turned away (err of Service.human).
func countTurnedAway(ctx context.Context, siteName, form string, err error) {
	result := formBot
	switch {
	case errors.Is(err, errForm):
		result = formExpired
	case errors.Is(err, errScript):
		result = formNoScript
	}
	countForm(ctx, siteName, form, result)
}

// limited counts and logs a form to an address that got enough e-mails for now; it is answered as if taken.
func (s *Service) limited(ctx context.Context, siteName, form string) {
	countForm(ctx, siteName, form, formLimited)
	s.cfg.Log.WarnContext(ctx, "enough e-mails to the address of a form; none is sent", "site", siteName,
		"form", form)
}

// event tells Config.Event of a form that was taken.
func (s *Service) event(r *http.Request, st *site.Site, event string) {
	if s.cfg.Event != nil {
		s.cfg.Event(r, st, event)
	}
}

// countLogin counts a sign-in of a visitor with what came of it.
func countLogin(ctx context.Context, siteName, result string) {
	logins.Add(ctx, 1, metric.WithAttributes(attribute.String("camus.site", siteName),
		attribute.String("camus.visitor.result", result)))
}
