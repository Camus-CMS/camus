// Command camus-cloudfront is a plugin of Camus (see package github.com/camus-cms/camus/plugin) that invalidates the
// cache of Amazon CloudFront: when a release goes live, what changed on the sites that use it, and at the push of a
// button in the editorial UI, a whole site or the paths somebody names.
//
// What changed it invalidates by path with a wildcard at the end (/news*), which takes the variants of a page along:
// its other views (/news.rss), the pages of an overview (/news?page=2), the sizes of an image (?w=800) and what lies
// in a folder, which its overview lists. The home page goes by / and /?*. CloudFront works on at most 15 paths with a
// wildcard at a time, so with more than 10 of them, or when something changed that many pages show (the navigation,
// the theme), it invalidates the whole distribution (/*).
//
// Or it invalidates by cache tag (invalidate_by: tags), where the live servers name the tags of their responses
// (live.cache_tags in the configuration of Camus, at most 50 of them, as CloudFront keeps no more) and the
// distribution reads them (CacheTagConfig with the same header): then exactly the pages that show something that
// changed are fetched again, also those that list or link to a changed page elsewhere, and a change of the
// navigation or of a shared part no longer invalidates all of it. A tag counts as one path for the price; with more
// than 100 tags it invalidates /*.
//
// It signs in as AWS programs do, through the default chain of the AWS SDK: the role of the pod (IRSA, EKS Pod
// Identity), of the task (ECS) or of the instance (EC2), a profile of ~/.aws, or keys in the environment. The plugin
// sees only the environment the server passes on: give it the variables of AWS with pass_env: ["AWS_*"]. It needs
// the permission cloudfront:CreateInvalidation on the distributions.
//
// Its environment besides:
//
//	CLOUDFRONT_ENDPOINT  another address of the API (default that of AWS)
//
// What each site sets for it in its definition (plugins: {cloudfront: {…}}): distribution_id, the distribution of
// its hosts; invalidate_by, paths (the default) or tags.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
	"github.com/aws/smithy-go"

	"github.com/camus-cms/camus/plugin"
)

// version is the version of the plugin.
const version = "1.0.0"

func main() {
	ctx := context.Background()
	// in the sandbox of Camus every request of the SDK goes through its proxy, those to the loopback as well (a server
	// of credentials at AWS_CONTAINER_CREDENTIALS_FULL_URI), which the SDK would otherwise send past it
	sdk := awshttp.NewBuildableClient().WithTransportOptions(func(tr *http.Transport) { tr.Proxy = plugin.Proxy })
	cfg, err := config.LoadDefaultConfig(ctx, config.WithHTTPClient(sdk))
	if err != nil {
		fmt.Fprintln(os.Stderr, "camus-cloudfront: the configuration of AWS:", err)
		os.Exit(2)
	}
	region := cfg.Region
	if cfg.Region == "" {
		cfg.Region = "us-east-1" // CloudFront is global; its API signs in this region
	}
	endpoint := strings.TrimSpace(os.Getenv("CLOUDFRONT_ENDPOINT"))
	client := cloudfront.NewFromConfig(cfg, func(o *cloudfront.Options) {
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
		}
	})
	served := newPlugin(client, time.Now)
	served.Manifest.Network = network(endpoint, region, os.Getenv("AWS_WEB_IDENTITY_TOKEN_FILE") != "")
	plugin.Serve(served)
}

// network are the hosts the plugin reaches: the API of CloudFront (or the endpoint named), and where the token of the
// role of a pod is named (IRSA, identity), the service of tokens of the region of the configuration, which turns it
// into credentials.
func network(endpoint, region string, identity bool) []string {
	hosts := []string{"cloudfront.amazonaws.com"}
	if endpoint != "" {
		hosts = []string{plugin.HostOf(endpoint)}
	}
	if identity && region != "" {
		hosts = append(hosts, "sts."+region+".amazonaws.com")
	}
	return hosts
}

// invalidator is the part of the API of CloudFront the plugin uses.
type invalidator interface {
	CreateInvalidation(
		ctx context.Context, params *cloudfront.CreateInvalidationInput, optFns ...func(*cloudfront.Options),
	) (*cloudfront.CreateInvalidationOutput, error)
}

// The texts of the answers of the actions.
const (
	siteMessage  = "CloudFront fetches the site again."
	pagesMessage = "CloudFront fetches the pages again."
)

// manifest is what the plugin tells Camus of itself.
var manifest = plugin.Manifest{
	API:     plugin.APIVersion,
	ID:      "cloudfront",
	Version: version,
	Title:   "CloudFront",
	Description: "Invalidates the cache of Amazon CloudFront when a release goes live: the pages and files that " +
		"changed, or the whole distribution when something changed that many pages show.",
	Events: []plugin.Subscription{{Type: plugin.EventReleaseLive}},
	Settings: []plugin.Field{
		{
			Name: "distribution_id", Label: "Distribution ID", Required: true,
			Help: "The distribution of the hosts of the site: in the console of CloudFront, in the list of the " +
				"distributions (E2QWRUHAPOMQZL).",
		},
		{
			Name: "invalidate_by", Label: "Invalidate by", Type: plugin.FieldSelect, Options: []string{"paths", "tags"},
			Default: "paths",
			Help: "paths: the pages that changed and the folders above them. tags: every page that shows something " +
				"that changed; the live servers must name the tags (live.cache_tags) in the header the distribution " +
				"reads (CacheTagConfig).",
		},
	},
	Actions: []plugin.Action{
		{
			ID: "invalidate-site", Context: plugin.ContextSite, Role: plugin.RolePublisher,
			Label:       "Invalidate the whole site",
			Description: "Everything CloudFront keeps of the distribution is fetched again.",
			Confirm: "Invalidate everything CloudFront keeps of the distribution? Until the pages are fetched again, " +
				"visitors wait a little longer.",
		},
		{
			ID: "invalidate-paths", Context: plugin.ContextSite, Role: plugin.RoleEditor,
			Label:       "Invalidate pages",
			Description: "The pages and files named, with their variants, are fetched again.",
			Params: []plugin.Field{{
				Name: "paths", Label: "Paths", Type: plugin.FieldTextarea, Required: true,
				Help: "One per line, at most 15: /events/summer, or the whole address. A folder takes what lies in " +
					"it along.",
			}},
		},
	},
	Translations: map[string]map[string]string{"de": {
		"Invalidates the cache of Amazon CloudFront when a release goes live: the pages and files that changed, or " +
			"the whole distribution when something changed that many pages show.": "Leert den Cache von Amazon " +
			"CloudFront, wenn ein Release live geht: die geänderten Seiten und Dateien, oder die ganze Distribution, " +
			"wenn sich etwas änderte, das viele Seiten zeigen.",
		"Distribution ID": "Distributions-ID",
		"The distribution of the hosts of the site: in the console of CloudFront, in the list of the distributions " +
			"(E2QWRUHAPOMQZL).": "Die Distribution der Hosts der Site: in der Konsole von CloudFront, in der Liste " +
			"der Distributionen (E2QWRUHAPOMQZL).",
		"Invalidate by": "Leeren nach",
		"paths":         "Pfaden",
		"tags":          "Tags",
		"paths: the pages that changed and the folders above them. tags: every page that shows something that " +
			"changed; the live servers must name the tags (live.cache_tags) in the header the distribution reads " +
			"(CacheTagConfig).": "Pfaden: die geänderten Seiten und die Ordner darüber. Tags: jede Seite, die etwas " +
			"Geändertes zeigt; die Live-Server müssen die Tags (live.cache_tags) in dem Header nennen, den die " +
			"Distribution liest (CacheTagConfig).",
		"Invalidate the whole site": "Die ganze Site leeren",
		"Everything CloudFront keeps of the distribution is fetched again.": "Alles, was CloudFront von der " +
			"Distribution zwischenspeichert, wird neu geholt.",
		"Invalidate everything CloudFront keeps of the distribution? Until the pages are fetched again, visitors " +
			"wait a little longer.": "Alles leeren, was CloudFront von der Distribution zwischenspeichert? Bis die " +
			"Seiten neu geholt sind, warten Besucher etwas länger.",
		"Invalidate pages": "Seiten leeren",
		"The pages and files named, with their variants, are fetched again.": "Die genannten Seiten und Dateien " +
			"werden mit ihren Varianten neu geholt.",
		"Paths": "Pfade",
		"One per line, at most 15: /events/summer, or the whole address. A folder takes what lies in it along.": "" +
			"Einer pro Zeile, höchstens 15: /events/summer oder die ganze Adresse. Ein Ordner nimmt mit, was in ihm " +
			"liegt.",
		siteMessage:  "CloudFront holt die Site neu.",
		pagesMessage: "CloudFront holt die Seiten neu.",
	}},
}

func newPlugin(api invalidator, now func() time.Time) *plugin.Plugin {
	return &plugin.Plugin{
		Manifest: manifest,
		OnEvent: func(ctx context.Context, event plugin.Event) error {
			if event.Type != plugin.EventReleaseLive {
				return nil
			}
			var live plugin.ReleaseLive
			if err := event.Decode(&live); err != nil {
				return err
			}
			var errs []error
			for _, changed := range live.Sites {
				reference := reference(event.ID, changed.Name)
				if _, err := invalidate(ctx, api, changed.Site, itemsOf(changed), reference); err != nil {
					errs = append(errs, fmt.Errorf("site %s: %w", changed.Name, err))
				}
			}
			return joinErrors(errs)
		},
		Actions: map[string]func(context.Context, plugin.ActionRequest) (plugin.ActionResult, error){
			"invalidate-site": func(ctx context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
				return act(ctx, api, req, []string{everything}, now, siteMessage)
			},
			"invalidate-paths": func(ctx context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
				items, err := namedPaths(req.Params["paths"])
				if err != nil {
					return plugin.ActionResult{}, err
				}
				return act(ctx, api, req, items, now, pagesMessage)
			},
		},
	}
}

// act invalidates the items for an action, and says so with message; the link leads to the distribution in the
// console of AWS, where its invalidations are listed.
func act(
	ctx context.Context, api invalidator, req plugin.ActionRequest, items []string, now func() time.Time,
	message string,
) (plugin.ActionResult, error) {
	reference := reference(fmt.Sprintf("%s@%d", req.Action, now().UnixNano()), req.Site.Name)
	if _, err := invalidate(ctx, api, req.Site, items, reference); err != nil {
		return plugin.ActionResult{}, err
	}
	distribution, _ := distributionOf(req.Site)
	return plugin.ActionResult{
		Message: message,
		Link:    "https://console.aws.amazon.com/cloudfront/v4/home#/distributions/" + url.PathEscape(distribution),
	}, nil
}

// joinErrors joins errs; it is permanent when every one is (the others may go away when the event comes again).
func joinErrors(errs []error) error {
	if len(errs) == 0 {
		return nil
	}
	err := errors.Join(errs...)
	if slices.ContainsFunc(errs, func(e error) bool { return !plugin.IsPermanent(e) }) {
		return err
	}
	return plugin.Permanent(err)
}

func distributionOf(st plugin.Site) (string, error) {
	distribution := strings.TrimSpace(st.Settings["distribution_id"])
	if distribution == "" {
		return "", plugin.Permanent(errors.New("the site sets no distribution_id"))
	}
	return distribution, nil
}

// everything is the path of all of a distribution.
const everything = "/*"

// maxWildcards is how many paths with a wildcard an event invalidates at most; with more, it invalidates everything.
// CloudFront works on at most 15 of them at a time.
const maxWildcards = 10

// maxNamed is how many paths an action takes.
const maxNamed = 15

// maxTags is how many tags an event invalidates at most; with more, it invalidates everything.
const maxTags = 100

// itemsOf are the paths and tags to invalidate for what changed on a site.
func itemsOf(changed plugin.SiteChanges) []string {
	if changed.Site.Settings["invalidate_by"] == "tags" && len(changed.Tags) > 0 {
		if len(changed.Tags) > maxTags || slices.Equal(changed.Tags, []string{changed.Tag}) {
			return []string{everything}
		}
		items := make([]string, 0, len(changed.Tags))
		for _, tag := range changed.Tags {
			items = append(items, "#"+tag)
		}
		return items
	}
	if changed.Everything {
		return []string{everything}
	}
	items := pathItems(changed.Paths)
	wildcards := 0
	for _, item := range items {
		if strings.HasSuffix(item, "*") {
			wildcards++
		}
	}
	if wildcards > maxWildcards {
		return []string{everything}
	}
	return items
}

// pathItems are the paths to invalidate for the public paths: each with what begins with it (/news*), but those a
// shorter one takes along already, and the home page, whose prefix would be all of it, by / and its variants (/?*).
func pathItems(paths []string) []string {
	var out []string
	for _, p := range covering(paths) {
		if p == "/" {
			out = append(out, "/", "/?*")
			continue
		}
		out = append(out, escape(p)+"*")
	}
	return out
}

// covering leaves out of the paths those a prefix of another one takes along already ("/news/a" with "/news"); "/"
// stands for the home page alone.
func covering(paths []string) []string {
	sorted := slices.Clone(paths)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	var out []string
	for _, candidate := range sorted {
		covered := slices.ContainsFunc(out, func(kept string) bool {
			return kept != "/" && strings.HasPrefix(candidate, kept)
		})
		if candidate == "/" || !covered {
			out = append(out, candidate)
		}
	}
	return out
}

// escape encodes in a path what CloudFront wants encoded, and nothing else: what is not ASCII, and the characters RFC
// 1738 calls unsafe. CloudFront invalidates nothing with "~" in it, encoded or not: a path is cut before it, and the
// wildcard takes it along.
func escape(p string) string {
	p, _, _ = strings.Cut(p, "~")
	var encoded strings.Builder
	for i := range len(p) {
		c := p[i]
		if c <= ' ' || c >= 0x7f || strings.IndexByte(`<>"#%{}|\^[]`+"`", c) >= 0 {
			fmt.Fprintf(&encoded, "%%%02X", c)
		} else {
			encoded.WriteByte(c)
		}
	}
	return encoded.String()
}

// namedPaths reads the paths somebody named, one per line: a path, or a whole address of which the path counts. Each
// takes what begins with it along, unless it ends in a wildcard of its own.
func namedPaths(text string) ([]string, error) {
	var named []string
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "/") {
			u, err := url.Parse(line)
			if err != nil || u.Host == "" {
				return nil, plugin.Permanent(fmt.Errorf("%q is neither a path nor an address", line))
			}
			line = u.Path
			if line == "" {
				line = "/"
			}
		}
		named = append(named, line)
	}
	if len(named) == 0 {
		return nil, plugin.Permanent(errors.New("no path named"))
	}
	if len(named) > maxNamed {
		return nil, plugin.Permanent(fmt.Errorf(
			"%d paths: CloudFront works on at most %d at a time; invalidate the whole site instead",
			len(named), maxNamed))
	}
	var out []string
	for _, p := range named {
		if prefix, ok := strings.CutSuffix(p, "*"); ok {
			out = append(out, escape(prefix)+"*")
		} else {
			out = append(out, pathItems([]string{p})...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// reference is the caller reference of an invalidation: the same for the same event and site, so that CloudFront
// makes one invalidation of an event it gets twice.
func reference(id, siteName string) string {
	sum := sha256.Sum256([]byte(id + "|" + siteName))
	return "camus-" + hex.EncodeToString(sum[:16])
}

// invalidate asks CloudFront to invalidate the items (paths and #tags) in the distribution of the site; id is the
// invalidation.
func invalidate(
	ctx context.Context, api invalidator, st plugin.Site, items []string, reference string,
) (string, error) {
	distribution, err := distributionOf(st)
	if err != nil {
		return "", err
	}
	if len(items) == 0 {
		return "", nil
	}
	out, err := api.CreateInvalidation(ctx, &cloudfront.CreateInvalidationInput{
		DistributionId: aws.String(distribution),
		InvalidationBatch: &types.InvalidationBatch{
			CallerReference: aws.String(reference),
			Paths:           &types.Paths{Quantity: aws.Int32(int32(len(items))), Items: items}, //nolint:gosec // few
		},
	})
	if err != nil {
		return "", failure(err)
	}
	if out.Invalidation == nil || out.Invalidation.Id == nil {
		return "", nil
	}
	return *out.Invalidation.Id, nil
}

// retryable are the errors of the API of CloudFront that go away.
var retryable = []string{
	"Throttling", "ThrottlingException", "TooManyInvalidationsInProgress", "ServiceUnavailable", "InternalError",
	"RequestTimeout", "RequestTimeoutException",
}

// failure is err as the plugin answers it: permanent where the request is wrong (no such distribution, no permission,
// a path CloudFront does not take), else it may go away (too many invalidations at work, the API is down, the
// network).
func failure(err error) error {
	err = fmt.Errorf("the API of CloudFront: %w", err)
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) || slices.Contains(retryable, apiErr.ErrorCode()) {
		return err
	}
	var response *awshttp.ResponseError
	if errors.As(err, &response) && response.HTTPStatusCode() >= 500 {
		return err
	}
	return plugin.Permanent(err)
}
