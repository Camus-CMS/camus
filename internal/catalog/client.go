package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/buildinfo"
	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/semver"
	"github.com/camus-cms/camus/internal/transport"
)

// MaxPackageSize is the largest ZIP of a package Camus takes, from a catalog or as an upload.
const MaxPackageSize = 20 << 20

// maxIndexSize is the largest index of a catalog Camus reads.
const maxIndexSize = 16 << 20

// maxImageSize is the largest picture or icon of a catalog Camus shows; maxImageCache how much of them it keeps, and
// imageMaxAge for how long.
const (
	maxImageSize  = 8 << 20
	maxImageCache = 64 << 20
	imageMaxAge   = time.Hour
)

// Source is a catalog Camus installs from: the address of its index, or a folder of this machine whose index Camus
// makes itself (see BuildIndex), and the keys it trusts for it.
type Source struct {
	URL string
	// Dir is a folder of packages in place of URL: its ZIPs with their signatures and withdrawals, and the pages of
	// the packages, as camus package index reads them.
	Dir  string
	Keys []*PublicKey
	// Builders are the keys of the pipelines that build its packages: where there are any, a version is offered only
	// with a build one of them signed (see Build).
	Builders []*PublicKey
	// Unsigned takes the ZIPs of the folder without signatures, for the development of packages (see Folder).
	Unsigned bool
	// MinAge is how long a version has to be in the catalog before it is offered as an update or installed as the
	// newest (see AvailableAt); 0: at once.
	MinAge time.Duration
}

// Address is how the configuration names the source: the address of its index, or its folder.
func (s *Source) Address() string {
	if s.Dir != "" {
		return s.Dir
	}
	return s.URL
}

// Client fetches the indexes and the packages of the sources. Only the editorial server uses it; its requests go
// through the proxy of the environment (HTTPS_PROXY) and say nothing about the installation but the version of Camus
// (User-Agent).
type Client struct {
	Sources []Source
	// HTTP makes the requests (nil: one with a time limit of a minute that reaches the host of a source as any other
	// request of the server does, and every other host only at an address on the internet; see sourceTransport).
	HTTP *http.Client
	// Camus is the version of Camus (buildinfo.Release), which the User-Agent names and which decides whether a package
	// suits it; "": not known, nothing is checked.
	Camus string
	// Seen keeps when this installation first saw each version (see SeenKey), beside the releases; nil: in memory only.
	Seen objectstore.Bucket

	mu       sync.Mutex
	offers   map[string]*Offer // the last offer of each source, by its address
	etags    map[string]string // of the index of each source; of a folder, what its files were (see folderStamp)
	images   map[string]*cachedImage
	seen     seenRecord // the first sightings, read from Seen once (see loadSeen)
	seenLost bool       // Seen held what could not be read: a source looked at the first time waits too

	web     *http.Client // the client of client() without HTTP, made once
	webOnce sync.Once
}

// cachedImage is a picture or an icon of a catalog, as it was fetched.
type cachedImage struct {
	data        []byte
	contentType string
	fetched     time.Time
}

// NewClient is a client of the sources, for this version of Camus.
func NewClient(sources []Source) *Client {
	return &Client{Sources: sources, Camus: buildinfo.Release}
}

// Offer is what a source offers, as far as its keys vouch for it.
type Offer struct {
	Source *Source
	// Index is its index, verified (see Index.Verify), with its addresses made absolute; nil when it was never fetched.
	Index *Index
	// Problems are what was left out of the index, and why.
	Problems []string
	// Fetched is when the index was fetched or found unchanged last.
	Fetched time.Time
	// Err is why the index could not be fetched at the last try; Index is then the one fetched before, if any.
	Err error

	icons map[string][]byte // of a folder: the icons Camus took from the ZIPs, by the name the index gives them
}

// Source is the source of the address, or nil.
func (c *Client) Source(address string) *Source {
	for i := range c.Sources {
		if c.Sources[i].Address() == address {
			return &c.Sources[i]
		}
	}
	return nil
}

// Offer is what the source offers: its index as it was fetched within maxAge, or else fetched anew (asking whether it
// changed, If-None-Match).
func (c *Client) Offer(ctx context.Context, source *Source, maxAge time.Duration) *Offer {
	if source.Dir != "" {
		return c.folderOffer(ctx, source)
	}
	c.mu.Lock()
	last := c.offers[source.URL]
	etag := c.etags[source.URL]
	c.mu.Unlock()
	if last != nil && last.Err == nil && time.Since(last.Fetched) < maxAge {
		return last
	}
	offer := &Offer{Source: source, Fetched: time.Now()}
	if last != nil {
		offer.Index, offer.Problems = last.Index, last.Problems
	}
	data, newTag, err := c.fetchIndex(ctx, source, etag, last != nil && last.Index != nil)
	switch {
	case err != nil:
		offer.Err = err
		if last != nil {
			offer.Fetched = last.Fetched
		}
	case data != nil: // nil: unchanged
		ix, err := ParseIndex(data)
		if err != nil {
			offer.Err, newTag = err, ""
			break
		}
		offer.Index, offer.Problems = ix.Verify(source.Keys, source.Builders)
		offer.Problems = append(offer.Problems, resolve(offer.Index, source.URL)...)
	}
	c.mu.Lock()
	if c.offers == nil {
		c.offers, c.etags = map[string]*Offer{}, map[string]string{}
	}
	c.offers[source.URL] = offer
	if err == nil {
		c.etags[source.URL] = newTag
	}
	c.mu.Unlock()
	c.noteSightings(ctx, offer)
	return offer
}

// fetchIndex fetches the index of the source; with cached, it asks whether it changed since etag, and answers no data
// when it did not.
func (c *Client) fetchIndex(ctx context.Context, source *Source, etag string, cached bool) ([]byte, string, error) {
	req, err := c.request(ctx, source.URL)
	if err != nil {
		return nil, "", err
	}
	if cached && etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotModified && cached:
		return nil, etag, nil
	case resp.StatusCode != http.StatusOK:
		return nil, "", fmt.Errorf("%s answered %s", source.URL, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxIndexSize+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxIndexSize {
		return nil, "", fmt.Errorf("the index of %s is larger than %d bytes", source.URL, maxIndexSize)
	}
	return data, resp.Header.Get("ETag"), nil
}

// folderOffer is what a folder offers: its index, made anew whenever its files changed. What cannot be read is left
// out, and its problems say why.
func (c *Client) folderOffer(ctx context.Context, source *Source) *Offer {
	address := source.Address()
	stamp, err := folderStamp(source.Dir)
	c.mu.Lock()
	last, lastStamp := c.offers[address], c.etags[address]
	c.mu.Unlock()
	if err == nil && last != nil && last.Err == nil && stamp == lastStamp {
		return last
	}
	offer := &Offer{Source: source, Fetched: time.Now()}
	if err == nil {
		folder := Folder{Keys: source.Keys, Builders: source.Builders, Unsigned: source.Unsigned, Lenient: true}
		offer.Index, offer.icons, offer.Problems, err = BuildIndex(ctx, os.DirFS(source.Dir), folder)
	}
	if err != nil {
		offer.Err, stamp = err, ""
		if last != nil { // what the folder offered before stays, with the reason it is not new
			offer.Index, offer.icons = last.Index, last.icons
			offer.Problems, offer.Fetched = last.Problems, last.Fetched
		}
	}
	c.mu.Lock()
	if c.offers == nil {
		c.offers, c.etags = map[string]*Offer{}, map[string]string{}
	}
	c.offers[address], c.etags[address] = offer, stamp
	c.mu.Unlock()
	c.noteSightings(ctx, offer)
	return offer
}

// folderStamp says what the files of the folder are: their names, sizes and times.
func folderStamp(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	sum := sha256.New()
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			return "", err
		}
		fmt.Fprintf(sum, "%s\x00%d\x00%d\n", entry.Name(), info.Size(), info.ModTime().UnixNano())
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// Download fetches the ZIP of the version of a package the source offers, and checks that it is the one its
// statement signed: its size and its hash.
func (c *Client) Download(ctx context.Context, source *Source, version *IndexVersion) ([]byte, error) {
	if version.Size > MaxPackageSize {
		return nil, fmt.Errorf("the package is larger than %d bytes", MaxPackageSize)
	}
	var data []byte
	var err error
	if source.Dir != "" {
		data, err = readFolderFile(source.Dir, version.URL, version.Size)
	} else {
		data, err = c.fetch(ctx, version.URL, version.Size)
	}
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != version.Size || hex.EncodeToString(sum[:]) != version.SHA256 {
		return nil, fmt.Errorf("%w: %s is not the file the catalog signed (its size or its hash differ)",
			ErrUntrusted, version.URL)
	}
	return data, nil
}

// fetch fetches the address, of at most limit bytes and a byte more, to see that it is larger.
func (c *Client) fetch(ctx context.Context, address string, limit int64) ([]byte, error) {
	data, _, err := c.fetchTyped(ctx, address, limit)
	return data, err
}

// fetchTyped fetches the address as fetch does, with its media type.
func (c *Client) fetchTyped(ctx context.Context, address string, limit int64) ([]byte, string, error) {
	req, err := c.request(ctx, address)
	if err != nil {
		return nil, "", err
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("%s answered %s", address, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", err
	}
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return data, mediaType, nil
}

// readFolderFile reads the file of the folder by its name alone, of at most limit bytes and a byte more.
func readFolderFile(dir, name string, limit int64) ([]byte, error) {
	if !fs.ValidPath(name) || strings.ContainsAny(name, `/\`) {
		return nil, fmt.Errorf("%q is no file of the folder", name)
	}
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit+1))
}

// ErrNotOffered is a picture the index of the source does not name.
var ErrNotOffered = errors.New("the catalog names no such picture")

// Image is a picture or an icon of a package the source offers, by the address its index gives it, with its media
// type: from the folder, or fetched and kept for a while. Only what the index names is fetched (ErrNotOffered), and
// only the pictures of ImageType, of at most 8 MB.
func (c *Client) Image(ctx context.Context, source *Source, address string) ([]byte, string, error) {
	offer := c.Offer(ctx, source, imageMaxAge)
	if offer.Index == nil || !offers(offer.Index, address) {
		return nil, "", fmt.Errorf("%w: %s", ErrNotOffered, address)
	}
	if source.Dir != "" {
		contentType := ImageType(address)
		if data, ok := offer.icons[address]; ok {
			return data, contentType, nil
		}
		data, err := readFolderFile(source.Dir, address, maxImageSize)
		if err == nil && len(data) > maxImageSize {
			err = fmt.Errorf("%s is larger than %d bytes", address, maxImageSize)
		}
		return data, contentType, err
	}
	c.mu.Lock()
	cached := c.images[address]
	c.mu.Unlock()
	if cached != nil && time.Since(cached.fetched) < imageMaxAge {
		return cached.data, cached.contentType, nil
	}
	data, mediaType, err := c.fetchTyped(ctx, address, maxImageSize)
	switch {
	case err != nil:
		return nil, "", err
	case len(data) > maxImageSize:
		return nil, "", fmt.Errorf("%s is larger than %d bytes", address, maxImageSize)
	case !ImageMediaType(mediaType):
		if mediaType = ImageType(address); mediaType == "" {
			return nil, "", fmt.Errorf("%s is no picture a catalog may show", address)
		}
	}
	c.keepImage(address, &cachedImage{data: data, contentType: mediaType, fetched: time.Now()})
	return data, mediaType, nil
}

// offers says whether the index names the address as an icon or a picture.
func offers(ix *Index, address string) bool {
	for _, p := range ix.Packages {
		if p.Icon == address {
			return true
		}
		for _, picture := range p.Pictures {
			if picture == address {
				return true
			}
		}
	}
	return false
}

// keepImage keeps the picture, and forgets the oldest while they are more than maxImageCache together.
func (c *Client) keepImage(address string, image *cachedImage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.images == nil {
		c.images = map[string]*cachedImage{}
	}
	c.images[address] = image
	addresses := make([]string, 0, len(c.images))
	total := 0
	for kept, cached := range c.images {
		addresses = append(addresses, kept)
		total += len(cached.data)
	}
	sort.Slice(addresses, func(i, j int) bool {
		return c.images[addresses[i]].fetched.Before(c.images[addresses[j]].fetched)
	})
	for _, oldest := range addresses {
		if total <= maxImageCache {
			break
		}
		total -= len(c.images[oldest].data)
		delete(c.images, oldest)
	}
}

func (c *Client) request(ctx context.Context, address string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	agent := "Camus"
	if c.Camus != "" {
		agent += "/" + c.Camus
	}
	req.Header.Set("User-Agent", agent)
	return req, nil
}

// client is the client the requests go out with: HTTP, or one that keeps a source's index from leading the server into
// its own network (see sourceTransport).
func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	c.webOnce.Do(func() {
		named := map[string]bool{}
		for _, source := range c.Sources {
			if address, err := url.Parse(source.URL); err == nil && source.URL != "" {
				named[originOf(address)] = true
			}
		}
		c.web = &http.Client{Timeout: time.Minute, Transport: &sourceTransport{
			named: named, own: transport.HTTP(), public: transport.PublicHTTP(),
		}}
	})
	return c.web
}

// sourceTransport sends a request to the host of a source, which an administrator named, as any other request of the
// server (the proxy of the environment, any address), and every other one only to an address on the internet, without
// a proxy (transport.PublicHTTP): the pictures and the packages that an index names at another host, and every step of
// a redirect away from that of the source. The index decides those addresses, and nothing signs them; they would else
// reach the server itself, its private network or the metadata of its cloud.
type sourceTransport struct {
	named       map[string]bool // the origin of each source (see originOf)
	own, public http.RoundTripper
}

func (t *sourceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.named[originOf(req.URL)] {
		return t.own.RoundTrip(req)
	}
	return t.public.RoundTrip(req)
}

// originOf is the scheme and host of an address, with its port, in small letters.
func originOf(address *url.URL) string {
	return strings.ToLower(address.Scheme + "://" + address.Host)
}

// resolve makes the addresses of the index absolute against that of the index, base. A version whose address is not
// one of http or https is left out, as are such pictures, icons and pages; the problems say which versions.
func resolve(ix *Index, base string) []string {
	if ix == nil {
		return nil
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return []string{err.Error()}
	}
	abs := func(ref string) string {
		if ref == "" {
			return ""
		}
		u, err := baseURL.Parse(ref)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return ""
		}
		return u.String()
	}
	var problems []string
	for i := range ix.Packages {
		pkg := &ix.Packages[i]
		pkg.Icon, pkg.Page = abs(pkg.Icon), abs(pkg.Page)
		pictures := []string{}
		for _, picture := range pkg.Pictures {
			if u := abs(picture); u != "" {
				pictures = append(pictures, u)
			}
		}
		pkg.Pictures = pictures
		versions := pkg.Versions[:0]
		for _, version := range pkg.Versions {
			if version.URL = abs(version.URL); version.URL == "" {
				problems = append(problems, fmt.Sprintf("%s %s: the address of its ZIP is none of http or https",
					pkg.Name, version.Version))
				continue
			}
			versions = append(versions, version)
		}
		pkg.Versions = versions
	}
	return problems
}

// ErrUnsuitable is a package that is not for this version of Camus.
var ErrUnsuitable = errors.New("the package is not for this version of Camus")

// Suits says whether a package for the versions of Camus camus (a range, see semver.ParseRange; "" for all) suits the
// version of Camus version: true or false, and checked false when that cannot be said, since the version of Camus is
// not known ("").
func Suits(camus, version string) (suits, checked bool) {
	if camus == "" {
		return true, true
	}
	if version == "" {
		return true, false
	}
	versions, err := semver.ParseRange(camus)
	if err != nil {
		return false, true
	}
	v, err := semver.Parse(version)
	if err != nil {
		return true, false
	}
	return versions.Contains(v), true
}
