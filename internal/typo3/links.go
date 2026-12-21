package typo3

import (
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/siteimport"
)

// The links and the files of TYPO3. A text links a page as t3://page?uid=12 (TYPO3 8 and later), as <link 12> (before),
// or by its address; a file as t3://file?uid=5 or by its path in fileadmin; a place in a page as #c34, the content
// element there. A file is a record of sys_file in a storage (fileadmin/), which content elements, pages and news
// show through records of sys_file_reference, with the descriptions of the file or their own.

// contentAnchor is a link to a content element: what TYPO3 gives each as its id ("#c34"), or the number of its page
// and its own ("12#34", TYPO3 7 and before).
var contentAnchor = regexp.MustCompile(`#c(\d+)\b|(?:^|[\s"'])\d+(?:,\d+)?#(\d+)\b`)

// storage is a storage of files of TYPO3: its uid, and the folder of the site it is ("fileadmin/").
type storage struct {
	uid  int
	base string
}

// readFiles indexes the files of the export: the storages, the files by their identifiers and names, the files of
// each field of a record, and the metadata of each file.
func (p *planner) readFiles() {
	for _, record := range p.export.All("sys_file_storage") {
		p.storages = append(p.storages, storage{uid: record.UID, base: storageBase(record.Field("configuration"))})
	}
	if len(p.storages) == 0 {
		p.storages = append(p.storages, storage{uid: 1, base: "fileadmin/"})
	}
	sort.Slice(p.storages, func(i, j int) bool { return p.storages[i].uid < p.storages[j].uid })
	for _, file := range p.export.All("sys_file") {
		p.byIdentifier[identifierKey(file.Int("storage"), file.Field("identifier"))] = file.UID
		name := strings.ToLower(file.Field("name"))
		p.byName[name] = append(p.byName[name], file.UID)
	}
	for _, reference := range p.export.All("sys_file_reference") {
		if deleted(reference) || reference.Int("hidden") == 1 {
			continue
		}
		key := refKey(reference.Field("tablenames"), reference.Int("uid_foreign"), reference.Field("fieldname"))
		p.refs[key] = append(p.refs[key], reference)
	}
	for _, list := range p.refs {
		sortBy(list, "sorting_foreign")
	}
	for _, metadata := range p.export.All("sys_file_metadata") {
		if metadata.Int("sys_language_uid") == 0 {
			p.metadata[metadata.Int("file")] = metadata
		}
	}
}

// storageBasePath is the folder of a storage in its configuration (a flexform of TYPO3).
var storageBasePath = regexp.MustCompile(`(?s)index="basePath">\s*<value index="vDEF">([^<]*)<`)

// storageBase is the folder of the site a storage is, by its configuration: "fileadmin/" where it names none.
func storageBase(configuration string) string {
	if match := storageBasePath.FindStringSubmatch(configuration); match != nil {
		if base := strings.Trim(strings.TrimSpace(match[1]), "/"); base != "" {
			return base + "/"
		}
	}
	return "fileadmin/"
}

func identifierKey(storageUID int, identifier string) string {
	return strconv.Itoa(storageUID) + ":" + strings.ToLower(identifier)
}

func refKey(table string, uid int, field string) string {
	return table + ":" + strconv.Itoa(uid) + ":" + field
}

// references are the files of a field of a record, in their order: those of its translation where it has its own,
// else those of its original.
func (p *planner) references(record *Record, field string) []*Record {
	if refs := p.refs[refKey(record.Table, record.UID, field)]; len(refs) > 0 {
		return refs
	}
	for _, parentField := range []string{"l18n_parent", "l10n_parent"} {
		if original := record.Int(parentField); original != 0 && record.Int("sys_language_uid") > 0 {
			return p.refs[refKey(record.Table, original, field)]
		}
	}
	return nil
}

// fileOf plans a file of TYPO3, once: its path in Camus, where it is fetched from, and its descriptions. It is nil for
// one the export does not name, and for a video on YouTube or Vimeo (see onlineVideo).
func (p *planner) fileOf(uid int) *siteimport.File {
	if filePath, ok := p.fileByUID[uid]; ok {
		return p.files[filePath]
	}
	record := p.export.Record("sys_file", uid)
	if record == nil || isOnline(record.Field("name")) {
		return nil
	}
	file := p.planFile(p.storageBaseOf(record.Int("storage")) + strings.TrimPrefix(record.Field("identifier"), "/"))
	if file == nil {
		return nil
	}
	if sha1 := strings.ToLower(record.Field("sha1")); p.export.Held[sha1] {
		file.Upload = sha1
	}
	if metadata := p.metadata[uid]; metadata != nil {
		file.Alt = siteimport.TextOnly(metadata.Field("alternative"))
		file.Caption = siteimport.TextOnly(metadata.Field("description"))
		if !siteimport.IsImage(file.Path) {
			file.Title = siteimport.TextOnly(metadata.Field("title"))
		}
	}
	p.fileByUID[uid] = file.Path
	return file
}

// storageBaseOf is the folder of the site a storage is; the storage 0 is the site itself (TYPO3 6 and before).
func (p *planner) storageBaseOf(uid int) string {
	for _, known := range p.storages {
		if known.uid == uid {
			return known.base
		}
	}
	if uid == 0 {
		return ""
	}
	return "fileadmin/"
}

// planFile plans the file at a path of the old site ("fileadmin/user_upload/photo.jpg"), once: its path in Camus
// below the folder of the files, with the folders it had in its storage.
func (p *planner) planFile(oldPath string) *siteimport.File {
	oldPath = strings.TrimPrefix(oldPath, "/")
	if existing, ok := p.fileByOld[strings.ToLower(oldPath)]; ok {
		return p.files[existing]
	}
	inStorage := oldPath
	for _, known := range p.storages {
		if strings.HasPrefix(strings.ToLower(oldPath), strings.ToLower(known.base)) {
			inStorage = oldPath[len(known.base):]
			break
		}
	}
	var segments []string
	for _, segment := range strings.Split(inStorage, "/") {
		if safe := strings.TrimLeft(siteimport.SafeName(segment), "_"); safe != "" {
			segments = append(segments, safe)
		}
	}
	if len(segments) == 0 {
		return nil
	}
	if last := len(segments) - 1; p.opts.JPEGForHEIC && media.IsHEIC(segments[last]) {
		segments[last] = media.JPEGName(segments[last])
	}
	want := path.Join(append([]string{p.opts.Media}, segments...)...)
	target, ext := want, path.Ext(want)
	for n := 2; p.taken[strings.ToLower(target)]; n++ {
		target = strings.TrimSuffix(want, ext) + "-" + strconv.Itoa(n) + ext
	}
	p.taken[strings.ToLower(target)] = true
	file := &siteimport.File{Path: target, URL: p.fileAddress(oldPath)}
	p.files[target] = file
	p.fileByOld[strings.ToLower(oldPath)] = target
	return file
}

// fileAddress is the address of a file on the old site, "" where the address of the site is not known.
func (p *planner) fileAddress(oldPath string) string {
	if p.base == nil {
		return ""
	}
	base := *p.base
	if !strings.HasSuffix(base.Path, "/") {
		base.Path += "/"
	}
	return base.ResolveReference(&url.URL{Path: oldPath}).String()
}

// available is the reference to a planned file, unless it could not be fetched.
func (p *planner) available(filePath string) (string, bool) {
	if p.opts.Missing[filePath] {
		return "", false
	}
	return "ref:/" + filePath, true
}

// fileRef is the reference to a file of TYPO3 by its uid.
func (p *planner) fileRef(uid int) (string, bool) {
	file := p.fileOf(uid)
	if file == nil {
		return "", false
	}
	return p.available(file.Path)
}

// processedImage is an image TYPO3 made smaller ("fileadmin/_processed_/a/b/csm_photo_4f1e2d3c4b.jpg"): the name of
// its original and its type.
var processedImage = regexp.MustCompile(`(?i)/_processed_/(?:.*/)?(?:csm_)?(.+?)_[0-9a-f]{10}\.([a-z0-9]+)$`)

// mediaRef is the reference to the file an image, a video or a link shows: by its uid where the HTML gives one, else
// by its address. ok is false for a file of another site, and for one that could not be fetched.
func (p *planner) mediaRef(src string, id int) (string, bool) {
	if id > 0 {
		if ref, ok := p.fileRef(id); ok {
			return ref, true
		}
	}
	return p.fileByAddress(src)
}

// fileByAddress is the reference to the file at an address of the old site: a file of the export by its path in its
// storage (or, for an image TYPO3 made smaller, by the name of its original), else one planned here to be fetched
// from there.
func (p *planner) fileByAddress(src string) (string, bool) {
	src = strings.TrimSpace(src)
	if src == "" || strings.HasPrefix(src, "data:") || !p.own(src) {
		return "", false
	}
	parsed, err := url.Parse(src)
	if err != nil {
		return "", false
	}
	oldPath := strings.TrimPrefix(parsed.Path, "/")
	if p.base != nil {
		oldPath = strings.TrimPrefix(oldPath, strings.TrimPrefix(strings.TrimSuffix(p.base.Path, "/")+"/", "/"))
	}
	for _, known := range p.storages {
		if strings.HasPrefix(strings.ToLower(oldPath), strings.ToLower(known.base)) {
			identifier := "/" + oldPath[len(known.base):]
			if uid, ok := p.byIdentifier[identifierKey(known.uid, identifier)]; ok {
				return p.fileRef(uid)
			}
		}
	}
	if match := processedImage.FindStringSubmatch("/" + oldPath); match != nil {
		if uids := p.byName[strings.ToLower(match[1]+"."+match[2])]; len(uids) == 1 {
			return p.fileRef(uids[0])
		}
		return "", false
	}
	if !siteimport.IsMediaFile(oldPath) {
		return "", false
	}
	file := p.planFile(oldPath)
	if file == nil {
		return "", false
	}
	return p.available(file.Path)
}

// own says whether an address is one of the old site (or relative to it).
func (p *planner) own(address string) bool {
	parsed, err := url.Parse(strings.TrimSpace(address))
	return err == nil && (parsed.Host == "" && parsed.Scheme == "" || p.hosts[siteimport.BareHost(parsed.Host)])
}

// ---- Targets ------------------------------------------------------------------------------------------------------

var (
	// pageNumber is a link to a page by its number as TYPO3 7 and before wrote it: "12", "12,3" (with a type of
	// page), "12#34" (a content element in it).
	pageNumber = regexp.MustCompile(`^(\d+)(?:,\d+)?(?:#c?(\d+))?$`)
	// emailAddress is an address of e-mail without mailto:, as a link of TYPO3 7 and before wrote it.
	emailAddress = regexp.MustCompile(`^[^@\s/:]+@[^@\s/:]+\.[a-z]{2,}$`)
	// domainFirst is an address without its scheme ("www.example.org/page"), which a link of TYPO3 takes as one of
	// another site.
	domainFirst = regexp.MustCompile(`(?i)^[a-z0-9-]+(\.[a-z0-9-]+)*\.[a-z]{2,}(/|$)`)
)

// target is what a link of TYPO3 leads to in Camus: a page or a file of the import, an anchor, another site; "" where
// Camus takes no link (to what was not taken, to a folder, javascript:). A link of TYPO3 is an address or a value of
// its own (see the top of this file), with what it opens in, its class and its title after it.
func (p *planner) target(link string) string {
	link = typolinkTarget(link)
	lower := strings.ToLower(link)
	switch {
	case link == "":
		return ""
	case strings.HasPrefix(link, "#"):
		return anchor(link[1:])
	case strings.HasPrefix(lower, "t3://"):
		return p.t3Target(link)
	case strings.HasPrefix(lower, "mailto:"), strings.HasPrefix(lower, "tel:"):
		return siteimport.Linkable(strings.ReplaceAll(link, " ", ""))
	case strings.HasPrefix(lower, "file:"):
		uid, _ := strconv.Atoi(link[len("file:"):])
		ref, _ := p.fileRef(uid)
		return ref
	case strings.HasPrefix(lower, "record:"): // record:tx_news:12
		if parts := strings.Split(link, ":"); len(parts) == 3 {
			return p.recordTarget(parts[1], parts[2])
		}
		return ""
	case pageNumber.MatchString(link):
		match := pageNumber.FindStringSubmatch(link)
		uid, _ := strconv.Atoi(match[1])
		fragment := ""
		if match[2] != "" {
			fragment = "c" + match[2]
		}
		return p.pageTarget(uid, 0, fragment)
	case emailAddress.MatchString(lower):
		return siteimport.Linkable("mailto:" + link)
	case domainFirst.MatchString(link) && !strings.HasPrefix(lower, "index.php"):
		link = "http://" + link
	}
	return p.addressTarget(link)
}

// typolinkTarget is the target of a link of TYPO3: its first part, the rest being what it opens in, its class and its
// title ("12 _blank - "Title"").
func typolinkTarget(link string) string {
	link = strings.TrimSpace(link)
	if strings.HasPrefix(link, `"`) {
		if end := strings.Index(link[1:], `"`); end >= 0 {
			return link[1 : end+1]
		}
	}
	first, _, _ := strings.Cut(link, " ")
	return first
}

// anchor is a link to a place in the page: "#c34" for a content element ("34" or "c34"), "" for a name that is no
// anchor of Camus.
func anchor(name string) string {
	switch {
	case name == "":
		return ""
	case strings.Trim(name, "0123456789") == "":
		return "#c" + name
	case siteimport.IsAnchorName(name):
		return "#" + name
	}
	return ""
}

// t3Target is what a link of TYPO3 8 and later (t3://…) leads to.
func (p *planner) t3Target(link string) string {
	parsed, err := url.Parse(link)
	if err != nil {
		return ""
	}
	query := parsed.Query()
	switch strings.ToLower(parsed.Host) {
	case "page":
		uid, _ := strconv.Atoi(query.Get("uid"))
		lang, _ := strconv.Atoi(query.Get("L"))
		return p.pageTarget(uid, lang, parsed.Fragment)
	case "file":
		if uid, err := strconv.Atoi(query.Get("uid")); err == nil {
			ref, _ := p.fileRef(uid)
			return ref
		}
		storageUID, identifier, _ := strings.Cut(query.Get("identifier"), ":")
		number, _ := strconv.Atoi(storageUID)
		if uid, ok := p.byIdentifier[identifierKey(number, identifier)]; ok {
			ref, _ := p.fileRef(uid)
			return ref
		}
	case "folder": // a folder of the site itself (storage 0) is an address; one of fileadmin shows nothing
		if storageUID := query.Get("storage"); storageUID == "0" {
			return p.addressTarget("/" + strings.TrimPrefix(query.Get("identifier"), "/"))
		}
	case "url":
		if address := query.Get("url"); !strings.HasPrefix(strings.ToLower(address), "t3:") {
			return p.target(address)
		}
	case "email":
		return siteimport.Linkable("mailto:" + strings.TrimPrefix(query.Get("email"), "mailto:"))
	case "phone", "telephone":
		number := query.Get("telephone") + query.Get("phone")
		return siteimport.Linkable("tel:" + strings.ReplaceAll(strings.TrimPrefix(number, "tel:"), " ", ""))
	case "record":
		return p.recordTarget(query.Get("identifier"), query.Get("uid"))
	}
	return ""
}

// pageTarget is the reference to a page by its uid, in a language (its translation, where it has one), with a place
// in it; "" for a page that was not taken.
func (p *planner) pageTarget(uid, lang int, fragment string) string {
	if translated, ok := p.transAddress[langKey{uid, lang}]; ok && lang > 0 {
		return "ref:/" + translated + anchor(fragment)
	}
	if pagePath, ok := p.address[uid]; ok {
		return "ref:/" + pagePath + anchor(fragment)
	}
	for _, translations := range p.translations { // a link to the translation itself
		for lang, translation := range translations {
			if translation.UID == uid && translation.Table == "pages" {
				return "ref:/" + p.transAddress[langKey{translation.Int("l10n_parent"), lang}] + anchor(fragment)
			}
		}
	}
	return ""
}

// recordTarget is the reference to a record a link names (t3://record?identifier=tx_news&uid=3): a news, where the
// link handler is one of the extension news.
func (p *planner) recordTarget(identifier, uidText string) string {
	uid, err := strconv.Atoi(uidText)
	if err != nil || !strings.Contains(strings.ToLower(identifier), "news") {
		return ""
	}
	if newsPath, ok := p.news[uid]; ok {
		return "ref:/" + newsPath
	}
	if newsPath, ok := p.newsTrans[uid]; ok {
		return "ref:/" + newsPath
	}
	return ""
}

// addressTarget is what a link to an address leads to: a page or a file of the import where the address is one of the
// old site that the import takes, the address as it is otherwise.
func (p *planner) addressTarget(link string) string {
	parsed, err := url.Parse(link)
	if err != nil || (parsed.Scheme != "" && parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	if !p.own(link) {
		return siteimport.Linkable(link)
	}
	fragment := anchor(parsed.Fragment)
	if id := parsed.Query().Get("id"); id != "" {
		uid, _ := strconv.Atoi(id)
		lang, _ := strconv.Atoi(parsed.Query().Get("L"))
		if target := p.pageTarget(uid, lang, parsed.Fragment); target != "" {
			return target
		}
	}
	key := p.oldPath(link)
	if target, ok := p.byOldPath[key]; ok {
		return target + fragment
	}
	if ref, ok := p.fileByAddress(link); ok {
		return ref
	}
	if key == "/" {
		return "ref:/" + fragment
	}
	return siteimport.Linkable(p.absolute(link))
}

// linkTarget is where a page that is a link leads (a link to an address, doktype 3, or to another page, doktype 4),
// in the language of shown, the page or its translation.
func (p *planner) linkTarget(page, shown *Record) string {
	if page.Int("doktype") == doktypeExternal {
		address := strings.TrimSpace(shown.Field("url"))
		if address == "" {
			address = strings.TrimSpace(page.Field("url"))
		}
		if !strings.Contains(address, ":") { // TYPO3 8 and before kept the scheme apart
			switch page.Int("urltype") {
			case 1:
				address = "http://" + address
			case 4:
				address = "https://" + address
			case 3:
				address = "mailto:" + address
			}
		}
		return p.target(address)
	}
	lang := shown.Int("sys_language_uid")
	switch page.Int("shortcut_mode") {
	case 1, 2: // the first page below it (or a random one, which is no address)
		for _, child := range p.children[page.UID] {
			if target := p.pageTarget(child.UID, lang, ""); target != "" {
				return target
			}
		}
		return ""
	case 3: // the page above it
		return p.pageTarget(page.Int("pid"), lang, "")
	}
	shortcut := page.Field("shortcut")
	shortcut = strings.TrimPrefix(shortcut, "pages_")
	uid, _ := strconv.Atoi(strings.TrimSpace(shortcut))
	return p.pageTarget(uid, lang, "")
}
