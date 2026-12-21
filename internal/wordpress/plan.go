package wordpress

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/siteimport"
)

// Options say where the import puts what it takes, and what of it.
type Options struct {
	Posts string // the folder of the posts in the site ("posts")
	Media string // the folder of the files ("media"); a file keeps the folders below wp-content/uploads ("2024/05")
	// Drafts takes drafts, posts waiting for review, private and scheduled ones too. They go offline at once (their
	// meta.offline_at is Now), so that publishing the site does not put them online.
	Drafts bool
	Now    time.Time
	// Missing are the files the second planning knows could not be fetched (their paths, as File.Path): a page shows
	// none of them, and a link to one leads to its old address.
	Missing map[string]bool
	// JPEGForHEIC plans a photo in HEIC as the JPEG an upload makes of it (media.convert_heic), so that the pages
	// point at that one.
	JPEGForHEIC bool
}

// planner works out the addresses of everything before the content is converted, so that every link finds its target.
type planner struct {
	opts    Options
	export  *Export
	byID    map[int]*Item
	hosts   map[string]bool // the hosts of the old site, without "www."
	base    *url.URL        // the address of the old site
	address map[int]string  // the public path of a post or a page in Camus ("/posts/hello-world")
	// an old path (lower case, without a slash at its end) → the target in Camus ("ref:/…")
	byOldPath map[string]string
	files     map[string]*siteimport.File // the path of a file in Camus → the file
	fileByOld map[string]string           // the old path of a file (lower case) → its path in Camus
	attached  map[int][]int               // a post → the images attached to it, in their order
	taken     map[string]bool             // the paths of files and pages (lower case) given out
	notes     *siteimport.Notes
	skipped   map[string]int
	items     []*Item // the post or the page each of the pages is made of, nil for an overview (see pages)
}

// Convert plans the import of an export (see the top of the package).
func Convert(export *Export, opts Options) *siteimport.Plan {
	if opts.Posts == "" {
		opts.Posts = "posts"
	}
	if opts.Media == "" {
		opts.Media = "media"
	}
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	planning := &planner{
		opts: opts, export: export, byID: map[int]*Item{}, hosts: map[string]bool{}, address: map[int]string{},
		byOldPath: map[string]string{}, files: map[string]*siteimport.File{}, fileByOld: map[string]string{},
		attached: map[int][]int{}, taken: map[string]bool{}, skipped: map[string]int{},
	}
	planning.notes = siteimport.NewNotes(planning.skipped)
	planning.index()
	plan := &siteimport.Plan{Skipped: planning.skipped, Language: language(export.Language)}
	pages := planning.pages()
	planning.mendAnchors(pages)
	plan.Pages = append(plan.Pages, pages...)
	plan.Pages = append(plan.Pages, planning.redirects(pages)...)
	plan.Navigation = planning.navigation()
	for _, file := range planning.files {
		plan.Files = append(plan.Files, file)
	}
	sort.Slice(plan.Files, func(i, j int) bool { return plan.Files[i].Path < plan.Files[j].Path })
	plan.Notes = planning.notes.List
	return plan
}

// language is the language of a site in WordPress as Camus names it: "de-DE" → "de".
func language(code string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	if before, _, ok := strings.Cut(strings.ReplaceAll(code, "_", "-"), "-"); ok {
		return before
	}
	return code
}

// ---- Addresses ----------------------------------------------------------------------------------------------------

// index reads the items: by ID, the hosts of the old site, the files of the attachments, and the addresses in Camus of
// the posts and pages that are taken.
func (p *planner) index() {
	p.base, _ = url.Parse(strings.TrimSpace(p.export.Link))
	if p.base != nil && p.base.Host != "" {
		p.hosts[siteimport.BareHost(p.base.Host)] = true
	}
	for i := range p.export.Items {
		item := &p.export.Items[i]
		p.byID[item.ID] = item
		if address, err := url.Parse(item.Link); err == nil && address.Host != "" && item.Type != "nav_menu_item" {
			p.hosts[siteimport.BareHost(address.Host)] = true
		}
	}
	for i := range p.export.Items {
		item := &p.export.Items[i]
		if item.Type == "attachment" && item.URL != "" {
			p.attachment(item)
		}
	}
	for _, items := range p.attached {
		sort.SliceStable(items, func(i, j int) bool { return p.byID[items[i]].Order < p.byID[items[j]].Order })
	}
	for i := range p.export.Items {
		item := &p.export.Items[i]
		if item.Type == "post" && p.takes(item) {
			p.place(item, p.opts.Posts, item.Slug)
		}
	}
	for i := range p.export.Items {
		item := &p.export.Items[i]
		if item.Type == "page" && p.takes(item) {
			p.pagePath(item, 0)
		}
	}
}

// takes says whether an item is taken: published ones, and with Options.Drafts those not yet or no longer public;
// never what is in the trash or behind a password. What is not taken is counted.
func (p *planner) takes(item *Item) bool {
	switch {
	case item.Password:
		p.note(item, "it is protected by a password in WordPress and was not taken")
		return false
	case item.Status == "publish":
		return true
	case item.Status == "trash" || item.Status == "auto-draft" || item.Status == "inherit":
		return false
	case p.opts.Drafts:
		return true
	}
	p.skipped["not published ("+item.Status+")"]++
	return false
}

// place gives a post or a page its address: folder/slug, the slug made safe for an address and unique.
func (p *planner) place(item *Item, folder, slug string) string {
	name := siteimport.SafeName(slug)
	if name == "" {
		name = siteimport.SafeName(item.Title)
	}
	if name == "" || name == "index" {
		name = item.Type + "-" + strconv.Itoa(item.ID)
	}
	address := path.Join("/", folder, name)
	for n := 2; p.taken[strings.ToLower(strings.TrimPrefix(address, "/"))]; n++ {
		address = path.Join("/", folder, name+"-"+strconv.Itoa(n))
	}
	p.taken[strings.ToLower(strings.TrimPrefix(address, "/"))] = true
	p.address[item.ID] = address
	p.link(item.Link, "ref:"+address)
	p.byOldPath["?p="+strconv.Itoa(item.ID)] = "ref:" + address
	p.byOldPath["?page_id="+strconv.Itoa(item.ID)] = "ref:" + address
	return address
}

// pagePath gives a page the address below that of its parent, as WordPress has it (/about/team).
func (p *planner) pagePath(item *Item, depth int) string {
	if address, ok := p.address[item.ID]; ok {
		return address
	}
	folder := ""
	if parent := p.byID[item.Parent]; parent != nil && parent.Type == "page" && p.takesQuietly(parent) && depth < 20 {
		folder = p.pagePath(parent, depth+1)
	}
	return p.place(item, folder, item.Slug)
}

// takesQuietly is takes without counting.
func (p *planner) takesQuietly(item *Item) bool {
	return !item.Password && (item.Status == "publish" || p.opts.Drafts && item.Status != "trash" &&
		item.Status != "auto-draft")
}

// attachment plans the file of an attachment: below the folder of the media, in the folders it had below
// wp-content/uploads.
func (p *planner) attachment(item *Item) {
	file := p.fileFor(item.URL)
	if file == nil {
		return
	}
	file.Alt = strings.TrimSpace(item.Meta["_wp_attachment_image_alt"])
	file.Caption = strings.TrimSpace(siteimport.TextOnly(item.Excerpt))
	if !siteimport.IsImage(file.Path) {
		file.Title = strings.TrimSpace(item.Title)
	}
	p.address[item.ID] = "/" + file.Path
	p.link(item.Link, "ref:/"+file.Path) // the page WordPress shows of an attachment
	p.byOldPath["?attachment_id="+strconv.Itoa(item.ID)] = "ref:/" + file.Path
	if item.Parent != 0 && siteimport.IsImage(file.Path) {
		p.attached[item.Parent] = append(p.attached[item.Parent], item.ID)
	}
}

// uploadsPath is the part of the path of a file below wp-content/uploads (a site of a network: below
// wp-content/uploads/sites/N).
var uploadsPath = regexp.MustCompile(`(?i)/wp-content/uploads/(?:sites/\d+/)?(.+)$`)

// fileFor plans the file at an address of the old site, once: its path in Camus, unique.
func (p *planner) fileFor(address string) *siteimport.File {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || parsed.Path == "" || strings.HasSuffix(parsed.Path, "/") {
		return nil
	}
	old := strings.ToLower(parsed.Path)
	if existing, ok := p.fileByOld[old]; ok {
		return p.files[existing]
	}
	upload := path.Base(parsed.Path)
	if match := uploadsPath.FindStringSubmatch(parsed.Path); match != nil {
		upload = match[1]
	}
	if decoded, err := url.PathUnescape(upload); err == nil {
		upload = decoded
	}
	var segments []string
	for _, segment := range strings.Split(upload, "/") {
		if safe := siteimport.SafeName(segment); safe != "" {
			segments = append(segments, safe)
		}
	}
	if len(segments) == 0 {
		return nil
	}
	if last := len(segments) - 1; p.opts.JPEGForHEIC && media.IsHEIC(segments[last]) {
		segments[last] = media.JPEGName(segments[last])
	}
	target := path.Join(append([]string{p.opts.Media}, segments...)...)
	ext := path.Ext(target)
	for n := 2; p.taken[strings.ToLower(target)]; n++ {
		target = strings.TrimSuffix(path.Join(append([]string{p.opts.Media}, segments...)...), ext) + "-" +
			strconv.Itoa(n) + ext
	}
	p.taken[strings.ToLower(target)] = true
	file := &siteimport.File{Path: target, URL: p.absolute(parsed).String(), Upload: upload}
	p.files[target] = file
	p.fileByOld[old] = target
	return file
}

// link notes that the old address of something leads to target in Camus.
func (p *planner) link(old, target string) {
	if key := p.oldPath(old); key != "" {
		p.byOldPath[key] = target
	}
}

// oldPath is the key of an old address of the site in byOldPath: its path in lower case without a slash at its end,
// or its query where WordPress names a post by its number (?p=12); "" for an address of another site.
func (p *planner) oldPath(address string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (parsed.Host != "" && !p.hosts[siteimport.BareHost(parsed.Host)]) {
		return ""
	}
	query := parsed.Query()
	for _, name := range []string{"p", "page_id", "attachment_id"} {
		if id := query.Get(name); id != "" {
			return "?" + name + "=" + id
		}
	}
	key := strings.ToLower(strings.TrimSuffix(parsed.Path, "/"))
	if base := p.basePath(); base != "" {
		key = strings.TrimPrefix(key, base)
	}
	if key == "" {
		return "/"
	}
	return key
}

// basePath is the path of the old site where WordPress lived in a folder (https://example.org/blog), "" otherwise.
func (p *planner) basePath() string {
	if p.base == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(p.base.Path, "/"))
}

// own says whether an address is one of the old site (or relative to it).
func (p *planner) own(address string) bool {
	parsed, err := url.Parse(strings.TrimSpace(address))
	return err == nil && (parsed.Host == "" && parsed.Scheme == "" || p.hosts[siteimport.BareHost(parsed.Host)])
}

// absolute is an address of the old site made absolute.
func (p *planner) absolute(parsed *url.URL) *url.URL {
	if p.base == nil || parsed.IsAbs() {
		return parsed
	}
	return p.base.ResolveReference(parsed)
}

// sizeSuffix is what WordPress adds to the name of an image it made smaller ("photo-1024x768.jpg") or scaled down when
// it was uploaded ("photo-scaled.jpg"); Camus makes its own sizes from the original.
var sizeSuffix = regexp.MustCompile(`(?i)-(?:\d+x\d+|scaled)(\.[a-z0-9]+)$`)

// jetpackCDN is an image of the site served by the CDN of Jetpack: https://i0.wp.com/example.org/wp-content/….
var jetpackCDN = regexp.MustCompile(`(?i)^https?://i[0-9]\.wp\.com/(.+)$`)

// mediaRef is the reference to the file of an image, a video or a document of the old site (by the ID of its
// attachment where the HTML gives one): its file in Camus, planned here where it is no attachment. ok is false for a
// file of another site, and for one that could not be fetched (Options.Missing).
func (p *planner) mediaRef(src string, id int) (string, bool) {
	if item := p.byID[id]; item != nil && item.Type == "attachment" {
		if address, ok := p.address[id]; ok && sameFile(address, src) {
			return p.available(strings.TrimPrefix(address, "/"))
		}
	}
	src = strings.TrimSpace(src)
	if match := jetpackCDN.FindStringSubmatch(src); match != nil {
		src = "https://" + strings.SplitN(match[1], "?", 2)[0]
	}
	if src == "" || strings.HasPrefix(src, "data:") || !p.own(src) {
		return "", false
	}
	parsed, err := url.Parse(src)
	if err != nil {
		return "", false
	}
	old := strings.ToLower(parsed.Path)
	for _, candidate := range []string{old, sizeSuffix.ReplaceAllString(old, "$1")} {
		if target, ok := p.fileByOld[candidate]; ok {
			return p.available(target)
		}
	}
	if !siteimport.IsMediaFile(parsed.Path) {
		return "", false
	}
	original := *parsed
	original.Path = sizeSuffix.ReplaceAllString(parsed.Path, "$1")
	original.RawQuery = ""
	file := p.fileFor(original.String())
	if file == nil {
		return "", false
	}
	return p.available(file.Path)
}

// sameFile says whether the address in an image is the file of the attachment, or a size of it: an image may name an
// attachment by its class and show another one.
func sameFile(attachment, src string) bool {
	parsed, err := url.Parse(src)
	if err != nil || src == "" {
		return true
	}
	name := strings.ToLower(path.Base(sizeSuffix.ReplaceAllString(parsed.Path, "$1")))
	safe := siteimport.SafeName(name)
	return safe == path.Base(attachment) ||
		strings.HasPrefix(path.Base(attachment), strings.TrimSuffix(safe, path.Ext(name)))
}

// available is the reference to a planned file, unless it could not be fetched.
func (p *planner) available(filePath string) (string, bool) {
	if p.opts.Missing[filePath] {
		return "", false
	}
	return "ref:/" + filePath, true
}

// attachmentRef is the reference to the file of an attachment by its ID.
func (p *planner) attachmentRef(id int) (string, bool) {
	item := p.byID[id]
	if item == nil || item.Type != "attachment" {
		return "", false
	}
	address, ok := p.address[id]
	if !ok {
		return "", false
	}
	return p.available(strings.TrimPrefix(address, "/"))
}

// attachedTo are the images attached to a post, in their order.
func (p *planner) attachedTo(id int) []int { return p.attached[id] }

// fileOfRef is the planned file a reference names (nil if none).
func (p *planner) fileOfRef(ref string) *siteimport.File {
	return p.files[strings.TrimPrefix(ref, "ref:/")]
}

// titleFile gives a document the title a link to it shows, where it has none of its own.
func (p *planner) titleFile(ref, title string) {
	if file := p.fileOfRef(ref); file != nil && file.Title == "" && !siteimport.IsImage(file.Path) {
		file.Title = strings.TrimSpace(title)
	}
}

// isImageLink says whether a link around an image leads to the image itself (a size of it, its attachment page, or
// its file): a theme of Camus shows the image large without it.
func (p *planner) isImageLink(href string) bool {
	if href == "" {
		return true
	}
	target := p.target(href)
	if target == "" {
		return false
	}
	file := p.fileOfRef(target)
	return file != nil && siteimport.IsImage(file.Path) || strings.HasPrefix(target, "ref:/"+p.opts.Media+"/")
}

// target is what a link to an address of WordPress leads to in Camus: a page or a file of the site where the address
// is one of the old site that the import takes, the overview of the posts for the archives of a category or a tag,
// the address as it is otherwise; "" where Camus takes no link (javascript:, an address with spaces that cannot be
// mended).
func (p *planner) target(href string) string {
	href = strings.TrimSpace(href)
	switch {
	case href == "":
		return ""
	case strings.HasPrefix(href, "#"):
		if siteimport.IsAnchorName(href[1:]) {
			return href
		}
		return ""
	case strings.HasPrefix(strings.ToLower(href), "mailto:"), strings.HasPrefix(strings.ToLower(href), "tel:"):
		return siteimport.Linkable(strings.ReplaceAll(href, " ", ""))
	}
	parsed, err := url.Parse(href)
	if err != nil {
		return ""
	}
	if parsed.Scheme != "" && parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ""
	}
	if !p.own(href) {
		return siteimport.Linkable(href)
	}
	fragment := ""
	if parsed.Fragment != "" && siteimport.IsAnchorName(parsed.Fragment) {
		fragment = "#" + parsed.Fragment
	}
	key := p.oldPath(href)
	if target, ok := p.byOldPath[key]; ok {
		if strings.HasPrefix(target, "ref:/"+p.opts.Media+"/") {
			fragment = ""
		}
		return target + fragment
	}
	if key == "/" {
		return "ref:/" + fragment
	}
	if siteimport.IsMediaFile(parsed.Path) {
		if ref, ok := p.mediaRef(href, 0); ok {
			return ref
		}
	}
	if archive := strings.Split(strings.Trim(key, "/"), "/"); len(archive) > 0 &&
		(archive[0] == "category" || archive[0] == "tag" || archive[0] == "author") {
		return "ref:/" + p.opts.Posts
	}
	return siteimport.Linkable(p.absolute(parsed).String())
}

// ---- Pages ----------------------------------------------------------------------------------------------------

// pages converts the posts and pages that are taken, and counts what is not. p.items says what each is made of.
func (p *planner) pages() []siteimport.Page {
	var out []siteimport.Page
	overview := false
	for i := range p.export.Items {
		item := &p.export.Items[i]
		switch item.Type {
		case "post", "page":
			address, ok := p.address[item.ID]
			if !ok {
				continue
			}
			page, madeOf := p.page(item, address, nil), item
			if strings.EqualFold(strings.TrimPrefix(address, "/"), p.opts.Posts) {
				page, madeOf = p.overview(item.Title), nil
				overview = true
				p.skipped["comments of the page of the posts"] += len(item.Replies)
			} else {
				page.Comments = comments(item.Replies)
			}
			out = append(out, page)
			p.items = append(p.items, madeOf)
			if item.Pings > 0 {
				p.skipped["pingbacks and trackbacks"] += item.Pings
			}
			if names := customFields(item.Meta); len(names) > 0 {
				p.skipped["custom fields"] += len(names)
				p.note(item, "its custom fields are left out: "+listed(names, maxNamed))
			}
		case "attachment", "nav_menu_item", "wp_block", "revision", "customize_changeset", "custom_css",
			"oembed_cache", "user_request", "wp_global_styles", "wp_navigation", "wp_template", "wp_template_part",
			"wp_font_family", "wp_font_face":
		default:
			p.skipped["post type "+item.Type]++
		}
	}
	if p.export.Comments > 0 {
		p.skipped["comments of the REST API"] += p.export.Comments
	}
	if !overview {
		out = append(out, p.overview(""))
		p.items = append(p.items, nil)
	}
	siteimport.Folders(out)
	return out
}

// comments are the approved comments of an item as the plan keeps them with its page.
func comments(replies []Reply) []siteimport.Comment {
	var out []siteimport.Comment
	for _, reply := range replies {
		comment := siteimport.Comment{
			ID: strconv.Itoa(reply.ID), At: reply.At, Name: reply.Author, Email: reply.Email,
			Text: siteimport.PlainText(reply.Content),
		}
		if reply.Parent != 0 {
			comment.Parent = strconv.Itoa(reply.Parent)
		}
		out = append(out, comment)
	}
	return out
}

// maxNamed is how many custom fields of an item its note names.
const maxNamed = 5

// customFields are the names of the custom fields of an item that hold a value, sorted: those of the box "Custom
// Fields" and of plugins such as Advanced Custom Fields, which a page of Camus has no field for. WordPress and the
// plugins keep what they need for themselves under names that begin with "_" (_thumbnail_id, _edit_lock, the keys of
// ACF to its fields); those are no fields of the post.
func customFields(meta map[string]string) []string {
	var names []string
	for name, value := range meta {
		if !strings.HasPrefix(name, "_") && strings.TrimSpace(value) != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// listed names the first limit of the names, and how many more there are.
func listed(names []string, limit int) string {
	if len(names) <= limit {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:limit], ", ") + " and " + strconv.Itoa(len(names)-limit) + " more"
}

// overview is the overview of the posts: the page of their folder.
func (p *planner) overview(title string) siteimport.Page {
	if title == "" {
		title = "Posts"
	}
	return siteimport.Page{
		Path: p.opts.Posts + "/index.yaml",
		Kind: "list",
		Model: yaml.MapSlice{
			{Key: "type", Value: "article-list"},
			{Key: "title", Value: title},
			{Key: "fields", Value: yaml.MapSlice{
				{Key: "source", Value: "/" + p.opts.Posts},
				{Key: "per_page", Value: 10},
				{Key: "layout", Value: "list"},
			}},
		},
	}
}

// page converts a post into an article, a page into a page.
func (p *planner) page(item *Item, address string, mended map[string]string) siteimport.Page {
	kind := "article"
	if item.Type == "page" {
		kind = "page"
	}
	body, elements := siteimport.Convert(item.Content, &pageSite{planner: p, item: item, mended: mended})
	title := siteimport.TextOnly(item.Title)
	if title == "" {
		title = "(" + item.Type + " " + strconv.Itoa(item.ID) + ")"
	}
	model := yaml.MapSlice{{Key: "type", Value: kind}, {Key: "title", Value: title}}
	var meta yaml.MapSlice
	if date := siteTime(item.Date); date != "" && kind == "article" {
		meta = append(meta, yaml.MapItem{Key: "date", Value: siteimport.QuotedTime(date)})
	}
	if author := p.export.Authors[item.Author]; author != "" && kind == "article" {
		meta = append(meta, yaml.MapItem{Key: "author", Value: author})
	} else if item.Author != "" && kind == "article" {
		meta = append(meta, yaml.MapItem{Key: "author", Value: item.Author})
	}
	if tags := p.tags(item); len(tags) > 0 {
		meta = append(meta, yaml.MapItem{Key: "tags", Value: tags})
	}
	if item.Status != "publish" {
		offline := siteimport.QuotedTime(p.opts.Now.Format("2006-01-02T15:04"))
		meta = append(meta, yaml.MapItem{Key: "offline_at", Value: offline})
		p.note(item, "it was "+status(item.Status)+" in WordPress: it stays offline until its time “Offline from” "+
			"is removed")
	}
	if len(meta) > 0 {
		model = append(model, yaml.MapItem{Key: "meta", Value: meta})
	}
	var fields yaml.MapSlice
	if excerpt := strings.TrimSpace(siteimport.TextOnly(item.Excerpt)); excerpt != "" {
		fields = append(fields, yaml.MapItem{Key: "teaser", Value: excerpt})
	}
	if thumbnail, _ := strconv.Atoi(strings.TrimSpace(item.Meta["_thumbnail_id"])); thumbnail != 0 {
		if ref, ok := p.attachmentRef(thumbnail); ok {
			fields = append(fields, yaml.MapItem{Key: "image", Value: ref})
		}
	}
	if body != "" {
		fields = append(fields, yaml.MapItem{Key: "body", Value: body})
	}
	if len(elements) > 0 {
		fields = append(fields, yaml.MapItem{Key: "elements", Value: elements})
	}
	if len(fields) > 0 {
		model = append(model, yaml.MapItem{Key: "fields", Value: fields})
	}
	return siteimport.Page{Path: strings.TrimPrefix(address, "/") + ".yaml", Kind: kind, Model: model, From: item.Link}
}

// mendAnchors converts the pages anew whose links lead to anchors the pages do not have, which publishing refuses
// (see siteimport.MendAnchors).
func (p *planner) mendAnchors(pages []siteimport.Page) {
	for i, mended := range siteimport.MendAnchors(pages) {
		item := p.items[i]
		if item == nil {
			continue
		}
		for _, reason := range siteimport.MendedNotes(mended) {
			p.note(item, reason)
		}
		again := p.page(item, p.address[item.ID], mended)
		again.Path = pages[i].Path // in the folder of its pages (see folders)
		pages[i] = again
	}
}

// status names a status of WordPress.
func status(name string) string {
	switch name {
	case "draft":
		return "a draft"
	case "pending":
		return "waiting for review"
	case "private":
		return "private"
	case "future":
		return "scheduled"
	}
	return name
}

// tags are the categories and tags of an item, the categories first; "Uncategorized", which WordPress gives every
// post without one, is left out.
func (p *planner) tags(item *Item) []any {
	var out []any
	seen := map[string]bool{}
	for _, domain := range []string{"category", "post_tag"} {
		for _, term := range item.Terms {
			name := siteimport.TextOnly(term.Name)
			if term.Domain != domain || name == "" || term.Slug == "uncategorized" || seen[strings.ToLower(name)] {
				continue
			}
			seen[strings.ToLower(name)] = true
			out = append(out, name)
		}
	}
	return out
}

// siteTime is a time of WordPress ("2024-05-12 14:30:00", in the time of the site) as Camus writes one
// ("2024-05-12T14:30"); "" where it has none ("0000-00-00 00:00:00").
func siteTime(text string) string {
	parsed, err := time.Parse("2006-01-02 15:04:05", strings.TrimSpace(text))
	if err != nil || parsed.Year() < 1971 {
		return ""
	}
	return parsed.Format("2006-01-02T15:04")
}

// redirects are the redirect pages at the old addresses of the posts and pages whose address changed, so that links
// and bookmarks keep working. An address that a page of the import has, or that WordPress gave by number (?p=12), gets
// none.
func (p *planner) redirects(pages []siteimport.Page) []siteimport.Page {
	taken := map[string]bool{}
	for _, page := range pages {
		bare := strings.TrimSuffix(strings.TrimSuffix(page.Path, ".yaml"), "/index")
		taken[strings.ToLower(bare)] = true
	}
	var out []siteimport.Page
	byNumber := 0
	for _, page := range pages {
		if page.From == "" || page.Kind == "list" {
			continue
		}
		old := p.oldPath(page.From)
		target := "/" + strings.TrimSuffix(strings.TrimSuffix(page.Path, ".yaml"), "/index")
		switch {
		case old == "" || old == "/":
			continue
		case strings.HasPrefix(old, "?"):
			byNumber++
			continue
		case strings.EqualFold(strings.TrimPrefix(old, "/"), strings.TrimPrefix(target, "/")):
			continue
		}
		segments := strings.Split(strings.Trim(old, "/"), "/")
		var safe []string
		for _, segment := range segments {
			if decoded, err := url.PathUnescape(segment); err == nil {
				segment = decoded
			}
			if name := siteimport.SafeName(segment); name != "" {
				safe = append(safe, name)
			}
		}
		where := strings.Join(safe, "/")
		if where == "" || taken[where] || where != strings.Join(segments, "/") {
			// an address Camus cannot have (other characters than those of a page's name) gets no redirect page
			if where != strings.Join(segments, "/") {
				p.skipped["redirects to addresses Camus cannot have"]++
			}
			continue
		}
		taken[where] = true
		title := titleOf(page.Model)
		out = append(out, siteimport.Page{
			Path: where + ".yaml",
			Kind: "redirect",
			Model: yaml.MapSlice{
				{Key: "type", Value: "redirect"},
				{Key: "title", Value: "Old address of “" + title + "”"},
				{Key: "fields", Value: yaml.MapSlice{
					{Key: "target", Value: "ref:" + target}, {Key: "status", Value: 301},
				}},
			},
			From: page.From,
		})
	}
	if byNumber > 0 {
		p.skipped["redirects from addresses with a number (?p=…)"] += byNumber
	}
	return out
}

func titleOf(model yaml.MapSlice) string {
	for _, item := range model {
		if item.Key == "title" {
			title, _ := item.Value.(string)
			return title
		}
	}
	return ""
}

// ---- Navigation -----------------------------------------------------------------------------------------------

// navigation is the menu of WordPress with the most entries, as the navigation of Camus: its entries in their order,
// those below an entry as its children. An entry leads to the page or the file it named in WordPress, to the overview
// of the posts for a category, or to its address.
func (p *planner) navigation() yaml.MapSlice {
	menus := map[string][]*Item{}
	for i := range p.export.Items {
		item := &p.export.Items[i]
		if item.Type != "nav_menu_item" || item.Status != "publish" {
			continue
		}
		for _, term := range item.Terms {
			if term.Domain == "nav_menu" {
				menus[term.Slug] = append(menus[term.Slug], item)
			}
		}
	}
	chosen := ""
	for name, items := range menus {
		if len(items) > len(menus[chosen]) || len(items) == len(menus[chosen]) && name < chosen {
			chosen = name
		}
	}
	if chosen == "" {
		return nil
	}
	if len(menus) > 1 {
		p.skipped["menus besides the navigation"] += len(menus) - 1
	}
	items := menus[chosen]
	sort.SliceStable(items, func(i, j int) bool { return items[i].Order < items[j].Order })
	byParent := map[int][]*Item{}
	known := map[int]bool{}
	for _, item := range items {
		known[item.ID] = true
	}
	for _, item := range items {
		parent, _ := strconv.Atoi(strings.TrimSpace(item.Meta["_menu_item_menu_item_parent"]))
		if !known[parent] {
			parent = 0
		}
		byParent[parent] = append(byParent[parent], item)
	}
	entries := p.menuEntries(byParent, 0, 0)
	if len(entries) == 0 {
		return nil
	}
	return yaml.MapSlice{
		{Key: "type", Value: "navigation"},
		{Key: "title", Value: "Navigation"},
		{Key: "fields", Value: yaml.MapSlice{{Key: "items", Value: entries}}},
	}
}

func (p *planner) menuEntries(byParent map[int][]*Item, parent, depth int) []any {
	var out []any
	for _, item := range byParent[parent] {
		label, target := p.menuEntry(item)
		if label == "" || target == "" {
			continue
		}
		entry := yaml.MapSlice{{Key: "label", Value: label}, {Key: "url", Value: target}}
		if depth < 3 {
			if children := p.menuEntries(byParent, item.ID, depth+1); len(children) > 0 {
				entry = append(entry, yaml.MapItem{Key: "children", Value: children})
			}
		}
		out = append(out, entry)
	}
	return out
}

// menuEntry is the label and the target of an entry of a menu.
func (p *planner) menuEntry(item *Item) (label, target string) {
	label = siteimport.TextOnly(item.Title)
	kind := item.Meta["_menu_item_type"]
	object, _ := strconv.Atoi(strings.TrimSpace(item.Meta["_menu_item_object_id"]))
	switch kind {
	case "post_type":
		linked := p.byID[object]
		address, ok := p.address[object]
		if linked == nil || !ok {
			p.skipped["menu entries leading to what was not taken"]++
			return "", ""
		}
		if label == "" {
			label = siteimport.TextOnly(linked.Title)
		}
		return label, "ref:" + address
	case "taxonomy", "post_type_archive":
		if label == "" {
			label = "Posts"
		}
		return label, "ref:/" + p.opts.Posts
	}
	return label, p.target(item.Meta["_menu_item_url"])
}

// ---- Notes ----------------------------------------------------------------------------------------------------

// note names what of an item was not taken, once.
func (p *planner) note(item *Item, reason string) {
	what := "the export"
	link := ""
	if item != nil {
		title := siteimport.TextOnly(item.Title)
		if title == "" {
			title = "#" + strconv.Itoa(item.ID)
		}
		what = fmt.Sprintf("%s “%s”", kindName(item.Type), title)
		link = item.Link
	}
	p.notes.Add(what, link, reason)
}

func kindName(postType string) string {
	switch postType {
	case "post":
		return "post"
	case "page":
		return "page"
	case "wp_block":
		return "reusable block"
	}
	return postType
}
