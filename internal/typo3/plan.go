package typo3

import (
	"fmt"
	"net/url"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/siteimport"
)

// Options say where the import puts what it takes, and what of it.
type Options struct {
	// News is the folder of the news of the extension news ("news"); empty: the folder of the page that lists them,
	// else "news".
	News  string
	Media string // the folder of the files ("media"); a file keeps the folders it had in fileadmin
	// Address is the address of the old site ("https://example.org"), where the export names none (it names it in the
	// configuration of its site, TYPO3 12 and later): links to it lead to the pages of the import, and the files the
	// export does not hold are fetched from there.
	Address string
	// Hidden takes hidden pages and news too, and those whose time has not come or is over, and those only signed-in
	// visitors saw. They go offline at once (their meta.offline_at is Now), so that publishing the site does not put
	// them online.
	Hidden bool
	// Languages are the codes of the languages of the old site by their numbers in TYPO3 (sys_language_uid; 0 the
	// default), where neither the export nor a configuration of its site (see ReadSiteConfig) names them.
	Languages map[int]string
	// Location is the time zone of the site: TYPO3 keeps its times as moments, Camus in the time of the site.
	Location *time.Location
	Now      time.Time
	// Missing are the files the second planning knows could not be fetched (their paths, as File.Path): a page shows
	// none of them, and a link to one leads to its old address.
	Missing map[string]bool
	// JPEGForHEIC plans a photo in HEIC as the JPEG an upload makes of it (media.convert_heic), so that the pages
	// point at that one.
	JPEGForHEIC bool
}

// The kinds of pages of TYPO3 (pages.doktype).
const (
	doktypeExternal  = 3   // a link to an address
	doktypeShortcut  = 4   // a link to another page
	doktypeBackend   = 6   // a section for the editors
	doktypeMount     = 7   // shows another branch of the tree
	doktypeSpacer    = 199 // a line in a menu
	doktypeFolder    = 254 // a folder of records
	doktypeRecycler  = 255 // the trash
	maxNavigationLvl = 3   // the levels of the navigation below the first
)

// planner works out the addresses of everything before the content is converted, so that every link finds its target.
type planner struct {
	opts      Options
	export    *Export
	base      *url.URL        // the address of the old site
	hosts     map[string]bool // the hosts of the old site, without "www."
	languages map[int]string  // sys_language_uid → the code of the language; 0 the default
	langPath  map[int]string  // sys_language_uid → the beginning of its old addresses ("/de")
	order     []int           // the further languages, in the order of the site
	root      *Record         // the home page
	children  map[int][]*Record
	// the pages of the default language that are taken (and the shortcuts and links among them) → their path in Camus
	// ("about/team"; "" the home page)
	address map[int]string
	// a page and a language → its translation in the export (see readPages)
	pageTranslations map[langKey]*Record
	translations     map[int]map[int]*Record // a page → its translations that are taken, by language
	transAddress     map[langKey]string      // a page and a language → the path of its translation ("de/ueber-uns")
	content          map[langKey][]*Record   // a page and a language → its content elements (-1: in every language)
	inside           map[int][]*Record       // a container (grid) → the content elements in it
	items            map[int][]*Record       // a content element → its items (tables of extensions, see itemsOf)
	categories       map[Ref][]*Record       // a record → its categories (sys_category)
	refs             map[string][]*Record    // "table:uid:field" → the files of a field, in their order
	metadata         map[int]*Record         // a file → its metadata in the default language
	news             map[int]string          // a news → its path in Camus
	newsTrans        map[int]string          // the translation of a news → its path in Camus
	newsFolder       string
	newsPage         int // the page that lists the news (0: none, the import makes the overview)
	files            map[string]*siteimport.File
	fileByUID        map[int]string    // a file of TYPO3 → its path in Camus
	byIdentifier     map[string]int    // "1:/user_upload/photo.jpg" (lower case) → the file
	byName           map[string][]int  // the name of a file (lower case) → the files of that name
	fileByOld        map[string]string // the path of a file on the old site (lower case) → its path in Camus
	storages         []storage
	byOldPath        map[string]string // an old path (lower case, without a slash at its end) → its target in Camus
	linked           map[int]bool      // the content elements a link leads to (#c12)
	taken            map[string]bool   // the paths of pages and files (lower case) given out
	notes            *siteimport.Notes
	skipped          map[string]int
	sources          []source // what each of the pages of the plan is made of (see build)
}

// langKey names a record in a language.
type langKey struct{ uid, lang int }

// source is what a page of the plan is made of: a page of TYPO3 or its translation, a news or its translation, or
// the overview of the news (none of both).
type source struct {
	page, news *Record
	lang       int
	path       string // its path in Camus, without .yaml
}

// Convert plans the import of an export (see the top of the package).
func Convert(export *Export, opts Options) *siteimport.Plan {
	if opts.Media == "" {
		opts.Media = "media"
	}
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	if opts.Location == nil {
		opts.Location = time.UTC
	}
	planning := &planner{
		opts: opts, export: export, hosts: map[string]bool{}, languages: map[int]string{}, langPath: map[int]string{},
		children: map[int][]*Record{}, address: map[int]string{}, pageTranslations: map[langKey]*Record{},
		translations: map[int]map[int]*Record{},
		transAddress: map[langKey]string{}, content: map[langKey][]*Record{}, inside: map[int][]*Record{},
		items: map[int][]*Record{}, categories: map[Ref][]*Record{},
		refs: map[string][]*Record{}, metadata: map[int]*Record{}, news: map[int]string{},
		newsTrans: map[int]string{}, files: map[string]*siteimport.File{}, fileByUID: map[int]string{},
		byIdentifier: map[string]int{}, byName: map[string][]int{}, fileByOld: map[string]string{},
		byOldPath: map[string]string{},
		linked:    map[int]bool{}, taken: map[string]bool{}, skipped: map[string]int{},
	}
	planning.notes = siteimport.NewNotes(planning.skipped)
	plan := &siteimport.Plan{Skipped: planning.skipped}
	if !planning.index() {
		planning.notes.Add("the export", "", "it holds no page of TYPO3")
		plan.Notes = planning.notes.List
		return plan
	}
	plan.Language = planning.languages[0]
	pages := planning.pages()
	siteimport.Folders(pages)
	planning.mendAnchors(pages)
	plan.Pages = append(plan.Pages, pages...)
	plan.Pages = append(plan.Pages, planning.redirects(pages)...)
	plan.Navigation = planning.navigation(0)
	if plan.Navigation != nil {
		plan.Pages = append(plan.Pages, planning.translatedNavigations()...)
	}
	plan.Languages = planning.usedLanguages(plan.Pages)
	for _, file := range planning.files {
		plan.Files = append(plan.Files, file)
	}
	sort.Slice(plan.Files, func(i, j int) bool { return plan.Files[i].Path < plan.Files[j].Path })
	plan.Notes = planning.notes.List
	return plan
}

// ---- Reading ------------------------------------------------------------------------------------------------------

// index reads the export: the site and its languages, the home page, the tree of pages, the content elements and the
// files of each, and the addresses in Camus of the pages and news that are taken. It is false for an export without
// pages.
func (p *planner) index() bool {
	config := p.siteConfig()
	p.readLanguages(config)
	p.readFiles()
	p.readContent()
	p.readPages()
	p.root = p.findRoot(config)
	if p.root == nil {
		return false
	}
	p.cutAboveRoot()
	p.reserve()
	p.place(p.root, "", true)
	p.countOutside()
	p.placeNews()
	return true
}

// siteConfig is the configuration of the site the export holds the root page of (TYPO3 12 and later), nil for none.
func (p *planner) siteConfig() *SiteConfig {
	for i := range p.export.Sites {
		if p.export.Record("pages", p.export.Sites[i].Root) != nil {
			return &p.export.Sites[i]
		}
	}
	return nil
}

// readLanguages reads the address of the old site and its languages: from the configuration of the site, else (TYPO3
// 11 and before) from the records of the languages, whose codes the default language lacks.
func (p *planner) readLanguages(config *SiteConfig) {
	address := strings.TrimSpace(p.opts.Address)
	if config != nil && address == "" && strings.HasPrefix(config.Base, "http") {
		address = config.Base
	}
	if parsed, err := url.Parse(address); err == nil && parsed.Host != "" {
		p.base = parsed
		p.hosts[siteimport.BareHost(parsed.Host)] = true
	}
	if config != nil {
		for _, language := range config.Languages {
			p.addLanguage(language.ID, language.Code, language.Base)
		}
		return
	}
	ids := make([]int, 0, len(p.opts.Languages))
	for id := range p.opts.Languages {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		code := languageCode(p.opts.Languages[id])
		base := "/" + code + "/"
		if id == 0 {
			base = "/"
		}
		p.addLanguage(id, code, base)
	}
	for _, language := range p.export.All("sys_language") {
		if code := languageCode(language.Field("language_isocode")); code != "" {
			p.addLanguage(language.UID, code, "/"+code+"/")
		}
	}
}

// addLanguage takes a language of the site with the beginning of its addresses ("/de/", "https://example.de/").
func (p *planner) addLanguage(id int, code, base string) {
	if code == "" {
		return
	}
	for other, known := range p.languages {
		if known == code && other != id || other == id {
			return // two languages of TYPO3 with one code, or one named twice: the first one counts
		}
	}
	p.languages[id] = code
	if parsed, err := url.Parse(strings.TrimSpace(base)); err == nil {
		if parsed.Host != "" {
			p.hosts[siteimport.BareHost(parsed.Host)] = true
		}
		p.langPath[id] = strings.ToLower(strings.TrimSuffix(parsed.Path, "/"))
	}
	if id != 0 {
		p.order = append(p.order, id)
	}
}

// readContent sorts the content elements by page and language, and those inside containers by container.
func (p *planner) readContent() {
	for _, element := range p.export.All("tt_content") {
		if deleted(element) {
			continue
		}
		p.markLinked(element.Field("bodytext"), element.Field("header_link"))
		for _, field := range []string{"tx_gridelements_container", "tx_container_parent"} {
			if parent := element.Int(field); parent != 0 {
				p.inside[parent] = append(p.inside[parent], element)
			}
		}
		if element.Int("tx_gridelements_container") != 0 || element.Int("tx_container_parent") != 0 {
			continue
		}
		key := langKey{element.Int("pid"), element.Int("sys_language_uid")}
		p.content[key] = append(p.content[key], element)
	}
	for _, news := range p.export.All("tx_news_domain_model_news") {
		p.markLinked(news.Field("bodytext"))
	}
	p.readItems()
	for _, list := range p.content {
		sortBy(list, "sorting")
	}
	for _, list := range p.inside {
		sortBy(list, "sorting")
	}
}

// markLinked notes the content elements the links in texts lead to (#c34, and 12#34 of TYPO3 7 and before), which
// keep their anchors.
func (p *planner) markLinked(texts ...string) {
	for _, text := range texts {
		for _, match := range contentAnchor.FindAllStringSubmatch(text, -1) {
			uid, _ := strconv.Atoi(match[1] + match[2])
			p.linked[uid] = true
		}
	}
}

// readItems indexes the records of extensions that are parts of a content element (the items of an accordion or of a
// group of cards of the Bootstrap Package: their field tt_content names the element), and the categories of each
// record (which the export names on the side of the category).
func (p *planner) readItems() {
	tables := make([]string, 0, len(p.export.Tables))
	for table := range p.export.Tables {
		tables = append(tables, table)
	}
	sort.Strings(tables)
	for _, table := range tables {
		if !strings.HasPrefix(table, "tx_") || table == "tx_news_domain_model_news" {
			continue
		}
		for _, item := range p.export.All(table) {
			if parent := item.Int("tt_content"); parent != 0 && !deleted(item) {
				p.items[parent] = append(p.items[parent], item)
				p.markLinked(item.Field("bodytext"), item.Field("link"))
			}
		}
	}
	for _, list := range p.items {
		sortBy(list, "sorting")
	}
	for _, category := range p.export.All("sys_category") {
		for _, item := range category.Rels["items"] {
			p.categories[item] = append(p.categories[item], category)
		}
	}
}

// readPages sorts the pages of the default language by the page above them, and finds the translations of each.
func (p *planner) readPages() {
	for _, page := range p.export.All("pages") {
		switch {
		case deleted(page):
		case page.Int("sys_language_uid") == 0:
			p.children[page.Int("pid")] = append(p.children[page.Int("pid")], page)
		default:
			p.addTranslation(langKey{page.Int("l10n_parent"), page.Int("sys_language_uid")}, page)
		}
	}
	for _, overlay := range p.export.All("pages_language_overlay") { // TYPO3 8 and before
		if !deleted(overlay) {
			p.addTranslation(langKey{overlay.Int("pid"), overlay.Int("sys_language_uid")}, overlay)
		}
	}
	for _, list := range p.children {
		sortBy(list, "sorting")
	}
}

// addTranslation notes the translation of a page into a language; of two, the first one counts.
func (p *planner) addTranslation(key langKey, translation *Record) {
	if _, there := p.pageTranslations[key]; !there && key.uid != 0 {
		p.pageTranslations[key] = translation
	}
}

// findRoot is the home page: the root page of the configuration of the site, else the first root of a site in the
// tree (is_siteroot), else the topmost page of the export.
func (p *planner) findRoot(config *SiteConfig) *Record {
	if config != nil {
		return p.export.Record("pages", config.Root)
	}
	var top []*Record
	for pid, pages := range p.children {
		if p.export.Record("pages", pid) == nil {
			top = append(top, pages...)
		}
	}
	sortBy(top, "sorting")
	queue := append([]*Record(nil), top...)
	for len(queue) > 0 {
		page := queue[0]
		queue = queue[1:]
		if page.Int("is_siteroot") == 1 {
			return page
		}
		queue = append(queue, p.children[page.UID]...)
	}
	if len(top) == 0 {
		return nil
	}
	return top[0]
}

// cutAboveRoot takes the home page from below the page above it: the tree of pages below it then holds no circle. A
// page has one page above it, so a circle that a page below the home page lies in passes through the home page. The
// configuration of a site may name any page its home page, one that lies below itself too: a page above itself, or
// above the trash it lies in, made the import go round until it had no memory or no stack left.
func (p *planner) cutAboveRoot() {
	above := p.root.Int("pid")
	p.children[above] = slices.DeleteFunc(p.children[above], func(page *Record) bool { return page == p.root })
}

// reserve keeps the names of the folders of the languages and of the files free of pages.
func (p *planner) reserve() {
	for _, code := range p.languages {
		p.taken[code] = true
	}
	p.taken[strings.ToLower(p.opts.Media)] = true
}

// countOutside counts the pages of the export outside the tree of the site.
func (p *planner) countOutside() {
	for _, page := range p.export.All("pages") {
		if page.Int("sys_language_uid") != 0 || deleted(page) {
			continue
		}
		if _, ok := p.address[page.UID]; !ok && !p.inTree(page) {
			p.skipped["pages outside the site"]++
		}
	}
}

// inTree says whether a page lies below the home page.
func (p *planner) inTree(page *Record) bool {
	for depth := 0; page != nil && depth < 100; depth++ {
		if page.UID == p.root.UID {
			return true
		}
		page = p.export.Record("pages", page.Int("pid"))
	}
	return false
}

// ---- The tree of pages --------------------------------------------------------------------------------------------

// place gives a page and the pages below it their paths in Camus: the path of its address in TYPO3 (its slug), else
// (TYPO3 8 and before) the path of the page above it and its title. A folder of records, a spacer and a mount point
// are no pages, but the pages below them are; the trash and what lies in it are taken by no one.
func (p *planner) place(page *Record, parent string, isRoot bool) {
	doktype := page.Int("doktype")
	switch doktype {
	case doktypeRecycler:
		p.skipped["pages in the trash of TYPO3"] += 1 + p.countBelow(page)
		return
	case doktypeFolder, doktypeSpacer, doktypeBackend, doktypeMount:
		p.skipped[doktypeName(doktype)]++
		for _, child := range p.children[page.UID] {
			p.place(child, parent, false)
		}
		return
	}
	pagePath := ""
	if !isRoot {
		pagePath = p.unique(p.pathOf(page, parent, p.root))
	}
	if why, _ := p.unseen(page); why == "" || p.opts.Hidden {
		p.address[page.UID] = pagePath
		p.link(p.oldAddress(page, 0), "ref:/"+pagePath)
		p.byOldPath["?id="+strconv.Itoa(page.UID)] = "ref:/" + pagePath
		p.placeTranslations(page, pagePath)
	} else {
		p.skipped[why]++
	}
	for _, child := range p.children[page.UID] {
		p.place(child, pagePath, false)
	}
}

// countBelow counts the pages below a page.
func (p *planner) countBelow(page *Record) int {
	count := 0
	for _, child := range p.children[page.UID] {
		count += 1 + p.countBelow(child)
	}
	return count
}

func doktypeName(doktype int) string {
	switch doktype {
	case doktypeFolder:
		return "folders of records (they are no pages)"
	case doktypeSpacer:
		return "spacers of menus"
	case doktypeMount:
		return "mount points"
	}
	return "sections for the editors"
}

// pathOf is the path of a page (a translation: relative to the folder of its language) by its address in TYPO3 below
// that of the home page, or by its title below the page above it.
func (p *planner) pathOf(page *Record, parent string, root *Record) string {
	slug := strings.Trim(page.Field("slug"), "/")
	rootSlug := ""
	if root != nil {
		rootSlug = strings.Trim(root.Field("slug"), "/")
	}
	if slug != "" && (rootSlug == "" || strings.HasPrefix(strings.ToLower(slug)+"/", strings.ToLower(rootSlug)+"/")) {
		slug = strings.Trim(slug[len(rootSlug):], "/")
		var segments []string
		for _, segment := range strings.Split(slug, "/") {
			if decoded, err := url.PathUnescape(segment); err == nil {
				segment = decoded
			}
			if safe := strings.TrimLeft(siteimport.SafeName(segment), "_"); safe != "" {
				segments = append(segments, safe)
			}
		}
		if len(segments) > 0 {
			return strings.Join(segments, "/")
		}
	}
	name := strings.TrimLeft(siteimport.SafeName(page.Field("title")), "_")
	if name == "" {
		name = "page-" + strconv.Itoa(page.UID)
	}
	return path.Join(parent, name)
}

// unique is a path no other page or file has yet, the path itself where it is free ("about", else "about-2").
func (p *planner) unique(want string) string {
	out := want
	for n := 2; p.taken[strings.ToLower(out)]; n++ {
		out = want + "-" + strconv.Itoa(n)
	}
	p.taken[strings.ToLower(out)] = true
	return out
}

// unseen says why visitors of the old site did not see a page, a news or a content element: hidden, its time not
// come yet or over, or for signed-in visitors only. count is what the import counts it as where it does not take it,
// note what a page it takes offline says of it; both "" for one they saw.
func (p *planner) unseen(record *Record) (count, note string) {
	kind := "pages"
	switch record.Table {
	case "tx_news_domain_model_news":
		kind = "news"
	case "tt_content":
		kind = "content elements"
	}
	now := p.opts.Now.Unix()
	switch {
	case record.Int("hidden") == 1:
		return "hidden " + kind, "it was hidden in TYPO3"
	case record.Int("starttime") > 0 && int64(record.Int("starttime")) > now:
		return kind + " whose time had not come yet", "its time had not come yet in TYPO3"
	case record.Int("endtime") > 0 && int64(record.Int("endtime")) <= now:
		return kind + " whose time was over", "its time was over in TYPO3"
	case restricted(record):
		return kind + " for signed-in visitors only", "only signed-in visitors saw it in TYPO3"
	}
	return "", ""
}

// restricted says whether only signed-in visitors saw a record (fe_group names groups, or any sign-in: -2).
func restricted(record *Record) bool {
	for _, group := range strings.Split(record.Field("fe_group"), ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(group)); err == nil && (n > 0 || n == -2) {
			return true
		}
	}
	return false
}

func deleted(record *Record) bool { return record.Int("deleted") == 1 }

// sortBy sorts records by a field that is a number (sorting), stably.
func sortBy(records []*Record, field string) {
	sort.SliceStable(records, func(i, j int) bool { return records[i].Int(field) < records[j].Int(field) })
}

// placeTranslations gives the translations of a page their paths, in the folders of their languages: by their own
// addresses in TYPO3, else by their titles below the translation of the page above.
func (p *planner) placeTranslations(page *Record, pagePath string) {
	for _, lang := range p.order {
		translation := p.translationOf(page, lang)
		if translation == nil {
			continue
		}
		if why, _ := p.unseen(translation); why != "" && !p.opts.Hidden {
			p.skipped[why]++
			continue
		}
		code := p.languages[lang]
		translated := code
		if page.UID != p.root.UID {
			parent := path.Join(code, path.Dir(pagePath))
			if above, ok := p.transAddress[langKey{page.Int("pid"), lang}]; ok {
				parent = above
			}
			own := p.pathOf(translation, strings.TrimPrefix(strings.TrimPrefix(parent, code), "/"),
				p.translationOf(p.root, lang))
			translated = p.unique(path.Join(code, own))
		}
		if p.translations[page.UID] == nil {
			p.translations[page.UID] = map[int]*Record{}
		}
		p.translations[page.UID][lang] = translation
		p.transAddress[langKey{page.UID, lang}] = translated
		p.link(p.oldAddress(translation, lang), "ref:/"+translated)
	}
}

// translationOf is the translation of a page into a language, nil for none: a page that names it as its original
// (l10n_parent), or (TYPO3 8 and before) a record of pages_language_overlay.
func (p *planner) translationOf(page *Record, lang int) *Record {
	if page == nil {
		return nil
	}
	return p.pageTranslations[langKey{page.UID, lang}]
}

// oldAddress is the path of the address a page or a news had in TYPO3, in a language ("" where it is not known: a
// news, whose address the routes of the site make).
func (p *planner) oldAddress(record *Record, lang int) string {
	slug := strings.TrimSpace(record.Field("slug"))
	if slug == "" {
		return ""
	}
	return p.langPath[lang] + "/" + strings.TrimPrefix(slug, "/")
}

// link notes that an old address leads to target in Camus.
func (p *planner) link(old, target string) {
	if key := p.oldPath(old); key != "" {
		if _, taken := p.byOldPath[key]; !taken {
			p.byOldPath[key] = target
		}
	}
}

// oldPath is the key of an old address of the site in byOldPath: its path in lower case without a slash at its end,
// or its query where TYPO3 names a page by its number (index.php?id=12); "" for an address of another site.
func (p *planner) oldPath(address string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || address == "" || (parsed.Host != "" && !p.hosts[siteimport.BareHost(parsed.Host)]) {
		return ""
	}
	if id := parsed.Query().Get("id"); id != "" {
		return "?id=" + id
	}
	key := strings.ToLower(strings.TrimSuffix(parsed.Path, "/"))
	if p.base != nil {
		key = strings.TrimPrefix(key, strings.ToLower(strings.TrimSuffix(p.base.Path, "/")))
	}
	if key == "" {
		return "/"
	}
	if !strings.HasPrefix(key, "/") {
		key = "/" + key
	}
	return key
}

// ---- News ---------------------------------------------------------------------------------------------------------

// placeNews gives the news of the extension news their paths: in the folder of the page that lists them (or
// Options.News), their translations in the version of that folder in their language.
func (p *planner) placeNews() {
	all := p.export.All("tx_news_domain_model_news")
	if len(all) == 0 {
		return
	}
	p.newsFolder, p.newsPage = p.opts.News, 0
	if list := p.newsListPage(); list != 0 && p.opts.News == "" {
		p.newsFolder, p.newsPage = p.address[list], list
	}
	if p.newsFolder == "" {
		p.newsFolder = "news"
	}
	if p.newsPage == 0 {
		p.taken[strings.ToLower(p.newsFolder)] = true
	}
	for _, news := range all {
		if news.Int("sys_language_uid") > 0 || deleted(news) {
			continue
		}
		if kind := news.Int("type"); kind != 0 {
			p.skipped["news that are links to a page or an address"]++
			continue
		}
		if why, _ := p.unseen(news); why != "" && !p.opts.Hidden {
			p.skipped[why]++
			continue
		}
		p.news[news.UID] = p.unique(path.Join(p.newsFolder, newsName(news)))
	}
	for _, news := range all {
		original := news.Int("l10n_parent")
		lang := news.Int("sys_language_uid")
		if _, ok := p.news[original]; !ok || lang <= 0 || deleted(news) || p.languages[lang] == "" {
			continue
		}
		if why, _ := p.unseen(news); why != "" && !p.opts.Hidden {
			p.skipped[why]++
			continue
		}
		p.newsTrans[news.UID] = p.unique(path.Join(p.newsFolderIn(lang), newsName(news)))
	}
}

// newsName is the name of a news in its folder: its own part of its address (path_segment), else its title.
func newsName(news *Record) string {
	for _, name := range []string{news.Field("path_segment"), news.Field("title")} {
		if safe := strings.TrimLeft(siteimport.SafeName(name), "_"); safe != "" {
			return safe
		}
	}
	return "news-" + strconv.Itoa(news.UID)
}

// newsListPage is the page whose content lists the news (the plugin of the extension news, not its detail view), 0
// for none. The home page does not count: its news would lie in the root of the site.
func (p *planner) newsListPage() int {
	for _, element := range p.export.All("tt_content") {
		pageUID := element.Int("pid")
		if pagePath, ok := p.address[pageUID]; !ok || pagePath == "" || element.Int("sys_language_uid") > 0 {
			continue
		}
		if newsPlugin(element) == "list" {
			return pageUID
		}
	}
	return 0
}

// newsFolderIn is the folder of the news in a further language: the translation of the page that lists them, else
// the folder of the news in the folder of the language.
func (p *planner) newsFolderIn(lang int) string {
	if translated, ok := p.transAddress[langKey{p.newsPage, lang}]; ok && p.newsPage != 0 {
		return translated
	}
	return path.Join(p.languages[lang], p.newsFolder)
}

// ---- Pages --------------------------------------------------------------------------------------------------------

// pages converts the pages that are taken and their translations, the news and theirs, and the overviews of the news
// where no page lists them. p.sources says what each is made of.
func (p *planner) pages() []siteimport.Page {
	var out []siteimport.Page
	add := func(made source) {
		out = append(out, p.build(made, nil))
		p.sources = append(p.sources, made)
	}
	p.walkTaken(p.root, func(page *Record) {
		add(source{page: page, path: p.address[page.UID]})
		for _, lang := range p.order {
			if translation := p.translations[page.UID][lang]; translation != nil {
				add(source{page: translation, lang: lang, path: p.transAddress[langKey{page.UID, lang}]})
			}
		}
	})
	if len(p.news) > 0 && p.newsPage == 0 {
		add(source{path: p.newsFolder})
	}
	overviews := map[int]bool{}
	for _, news := range p.export.All("tx_news_domain_model_news") {
		if newsPath, ok := p.news[news.UID]; ok {
			add(source{news: news, path: newsPath})
		}
		if translated, ok := p.newsTrans[news.UID]; ok {
			lang := news.Int("sys_language_uid")
			if !overviews[lang] && p.newsTranslatedOverview(lang) {
				overviews[lang] = true
				add(source{lang: lang, path: p.newsFolderIn(lang)})
			}
			add(source{news: news, lang: lang, path: translated})
		}
	}
	return out
}

// newsTranslatedOverview says whether the news of a language need an overview of their own: their folder is no
// translation of a page.
func (p *planner) newsTranslatedOverview(lang int) bool {
	_, ok := p.transAddress[langKey{p.newsPage, lang}]
	return p.newsPage == 0 || !ok
}

// walkTaken calls fn for every page below the home page (and itself) that is taken, in the order of the tree.
func (p *planner) walkTaken(page *Record, fn func(*Record)) {
	if _, ok := p.address[page.UID]; ok {
		fn(page)
	}
	for _, child := range p.children[page.UID] {
		p.walkTaken(child, fn)
	}
}

// mendAnchors converts the pages anew whose links lead to anchors the pages do not have, which publishing refuses
// (see siteimport.MendAnchors).
func (p *planner) mendAnchors(pages []siteimport.Page) {
	for i, mended := range siteimport.MendAnchors(pages) {
		made := p.sources[i]
		again := p.build(made, mended)
		for _, reason := range siteimport.MendedNotes(mended) {
			p.note(made, reason)
		}
		again.Path = pages[i].Path // in the folder of its pages (see siteimport.Folders)
		pages[i] = again
	}
}

// usedLanguages are the further languages the plan has pages in, in the order of the site.
func (p *planner) usedLanguages(pages []siteimport.Page) []string {
	used := map[string]bool{}
	for _, page := range pages {
		first, _, _ := strings.Cut(page.Path, "/")
		used[first] = true
	}
	var out []string
	for _, lang := range p.order {
		if code := p.languages[lang]; used[code] {
			out = append(out, code)
		}
	}
	return out
}

// ---- Redirects ----------------------------------------------------------------------------------------------------

// redirects are the redirect pages of the redirects of TYPO3 (the module Redirects) whose old addresses Camus can
// have and no page has.
func (p *planner) redirects(pages []siteimport.Page) []siteimport.Page {
	taken := map[string]bool{}
	for _, page := range pages {
		bare := strings.TrimSuffix(strings.TrimSuffix(page.Path, ".yaml"), "/index")
		taken[strings.ToLower(bare)] = true
	}
	var out []siteimport.Page
	for _, redirect := range p.export.All("sys_redirect") {
		if deleted(redirect) || redirect.Int("disabled") == 1 {
			continue
		}
		if redirect.Int("is_regexp") == 1 {
			p.skipped["redirects by a pattern"]++
			continue
		}
		old := strings.Trim(strings.TrimSpace(redirect.Field("source_path")), "/")
		var safe []string
		for _, segment := range strings.Split(old, "/") {
			if decoded, err := url.PathUnescape(segment); err == nil {
				segment = decoded
			}
			safe = append(safe, siteimport.SafeName(segment))
		}
		where := strings.Join(safe, "/")
		target := p.target(redirect.Field("target"))
		switch {
		case old == "" || where != old:
			p.skipped["redirects from addresses Camus cannot have"]++
			continue
		case taken[where] || target == "":
			p.skipped["redirects from addresses a page has, or to what was not taken"]++
			continue
		}
		taken[where] = true
		status := redirect.Int("target_statuscode")
		if status < 301 || status > 308 {
			status = 301
		}
		out = append(out, redirectPage(where+".yaml", "Old address /"+old, target, status, ""))
	}
	return out
}

// redirectPage is a page that sends whoever opens it on to target.
func redirectPage(pagePath, title, target string, status int, from string) siteimport.Page {
	return siteimport.Page{
		Path: pagePath,
		Kind: "redirect",
		Model: yaml.MapSlice{
			{Key: "type", Value: "redirect"},
			{Key: "title", Value: title},
			{Key: "fields", Value: yaml.MapSlice{{Key: "target", Value: target}, {Key: "status", Value: status}}},
		},
		From: from,
	}
}

// ---- Navigation ---------------------------------------------------------------------------------------------------

// navigation is the tree of pages as the navigation of the site, in a language: the pages below the home page that
// TYPO3 shows in its menus (not hidden from them, nav_hide), and below each those below it, three levels deep. In a
// further language only the pages translated into it, by their translated titles; they lead to the originals, which a
// page of that language shows in its version (see "Content in several languages" in docs/SETUP.md).
func (p *planner) navigation(lang int) yaml.MapSlice {
	entries := p.menuEntries(p.root, lang, 0)
	if len(entries) == 0 {
		return nil
	}
	title := "Navigation"
	model := yaml.MapSlice{{Key: "type", Value: "navigation"}, {Key: "title", Value: title}}
	if lang != 0 {
		model = append(model, yaml.MapItem{Key: "meta", Value: yaml.MapSlice{
			{Key: "translation_of", Value: "ref:/_navigation"},
		}})
	}
	return append(model, yaml.MapItem{Key: "fields", Value: yaml.MapSlice{{Key: "items", Value: entries}}})
}

func (p *planner) menuEntries(parent *Record, lang, depth int) []any {
	var out []any
	for _, page := range p.children[parent.UID] {
		pagePath, ok := p.address[page.UID]
		shown := page
		if lang != 0 {
			shown = p.translations[page.UID][lang]
		}
		if !ok || shown == nil || page.Int("nav_hide") == 1 || shown.Int("nav_hide") == 1 {
			continue
		}
		label := siteimport.TextOnly(shown.Field("nav_title"))
		if label == "" {
			label = siteimport.TextOnly(shown.Field("title"))
		}
		target := "ref:/" + pagePath
		switch page.Int("doktype") {
		case doktypeExternal, doktypeShortcut:
			target = p.linkTarget(page, shown)
		}
		if label == "" || target == "" {
			continue
		}
		entry := yaml.MapSlice{{Key: "label", Value: label}, {Key: "url", Value: target}}
		if depth < maxNavigationLvl {
			if children := p.menuEntries(page, lang, depth+1); len(children) > 0 {
				entry = append(entry, yaml.MapItem{Key: "children", Value: children})
			}
		}
		out = append(out, entry)
	}
	return out
}

// translatedNavigations are the navigations of the further languages, in the folders of the languages.
func (p *planner) translatedNavigations() []siteimport.Page {
	var out []siteimport.Page
	for _, lang := range p.order {
		if model := p.navigation(lang); model != nil {
			out = append(out, siteimport.Page{
				Path: path.Join(p.languages[lang], "_navigation.yaml"), Kind: "navigation", Model: model,
			})
		}
	}
	return out
}

// ---- Notes --------------------------------------------------------------------------------------------------------

// note names what of a page or a news was not taken, or not as it was, once.
func (p *planner) note(made source, reason string) {
	what, link := "the overview of the news", ""
	switch {
	case made.page != nil:
		what = fmt.Sprintf("page “%s”", titleOf(made.page))
		if p.base != nil { // the old page, where the address of the old site is known
			link = p.absolute(p.oldAddress(made.page, made.lang))
		}
	case made.news != nil:
		what = fmt.Sprintf("news “%s”", titleOf(made.news))
	}
	if code := p.languages[made.lang]; made.lang != 0 && code != "" {
		what += " (" + code + ")"
	}
	p.notes.Add(what, link, reason)
}

// titleOf is the title of a page or a news, its number where it has none.
func titleOf(record *Record) string {
	if title := siteimport.TextOnly(record.Field("title")); title != "" {
		return title
	}
	return "#" + strconv.Itoa(record.UID)
}

// absolute is an old address made absolute, where the address of the old site is known.
func (p *planner) absolute(address string) string {
	if address == "" || p.base == nil {
		return address
	}
	parsed, err := url.Parse(address)
	if err != nil {
		return address
	}
	return p.base.ResolveReference(parsed).String()
}
