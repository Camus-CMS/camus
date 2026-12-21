package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/camus-cms/camus/internal/buildinfo"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/pipeline"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// releaseHTML renders the HTML of the pages of a release as the live servers show them to visitors who have not signed
// in (see publish.HTMLPages): with the renderer, listing what the phases of engine show to them.
type releaseHTML struct {
	renderer *render.Renderer
	engine   *pipeline.Engine
	profile  string
}

func (h releaseHTML) SiteHTML(
	ctx context.Context, src resource.Driver, contentSite *site.Site, use func(full, version string, spec media.Spec),
) (publish.SiteHTML, error) {
	visible, offline := h.engine.Visible(ctx, src, contentSite)
	return h.renderer.SiteHTML(ctx, src, contentSite, visible, offline, use)
}

func (h releaseHTML) HTMLProfile() string { return h.profile }

// htmlProfile names how this server renders the HTML of the pages of a release (see publish.HTMLPages.HTMLProfile): the
// version of Camus, and a hash of the settings the HTML depends on beside the release: the image variants the pages ask
// for, the subscriptions the overviews offer, the addresses the blocker hides from the lists.
func htmlProfile(cfg *config.Config, variants *media.Variants) string {
	shown := ""
	if variants.Enabled() {
		shown = variants.Profile()
	}
	settings, _ := json.Marshal(struct {
		Variants      string   `json:"variants"`
		Subscriptions bool     `json:"subscriptions"`
		Blocked       []string `json:"blocked"`
	}{shown, cfg.Visitors.Dir != "", cfg.Blocker.Deny})
	sum := sha256.Sum256(settings)
	return buildinfo.Version() + "+" + hex.EncodeToString(sum[:6])
}

// htmlWarningAhead is how long before the HTML of the live release ends a live server warns of it.
const htmlWarningAhead = 30 * 24 * time.Hour

// checkHTML warns where a live server cannot deliver the HTML of a release as it keeps it: it was rendered with other
// settings than this server's, or it ends soon (the editorial server renews it before, see publish.Publisher.RenewHTML;
// after its end the live servers render the pages).
func checkHTML(log *slog.Logger, profile string, driver *publish.ReleaseDriver, now time.Time) {
	until := driver.HTMLUntil()
	if until.IsZero() {
		return
	}
	if driver.HTMLProfile() != profile {
		log.Warn("the HTML of the pages of the release was rendered with another version of Camus or other settings "+
			"(media.variants, visitors, blocker) than this server's: it is delivered as the release keeps it",
			"release", driver.Revision(), "rendered", driver.HTMLProfile(), "here", profile)
	}
	if until.Sub(now) < htmlWarningAhead {
		log.Warn("the HTML of the pages of the release ends soon; the editorial server renews it, after its end the "+
			"live servers render the pages", "release", driver.Revision(), "until", until.UTC().Format(time.RFC3339))
	}
}
