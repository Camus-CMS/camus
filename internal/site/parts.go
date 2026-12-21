package site

import (
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
)

// PartPeople are the people of a part of a site (see Site.Parts): a folder, a page or a file with managers and editors
// of its own, and, where it is hidden, readers.
type PartPeople struct {
	Managers authz.People `yaml:"managers,omitempty" json:"managers"`
	Editors  authz.People `yaml:"editors,omitempty"  json:"editors"`
	// Readers see a hidden part without changing it.
	Readers authz.People `yaml:"readers,omitempty" json:"readers"`
	// Hidden: on the editorial server only the people of the part see it, besides those who run the site and the
	// managers of the parts around it; for everybody else it is not there (see Site.Sees). The live site shows what is
	// published of it as any other page; who may see it there, its settings of access say.
	Hidden bool `yaml:"hidden,omitempty" json:"hidden"`
}

// Empty says whether the part names nobody.
func (f PartPeople) Empty() bool { return f.Managers.Empty() && f.Editors.Empty() && f.Readers.Empty() }

// Includes says whether who is one of the people of the part: a manager, an editor, or a reader.
func (f PartPeople) Includes(who *authz.Principal) bool {
	return f.Managers.Includes(who) || f.Editors.Includes(who) || f.Readers.Includes(who)
}

// Clean is the same people, cleaned (see authz.People.Clean).
func (f PartPeople) Clean() PartPeople {
	return PartPeople{
		Managers: f.Managers.Clean(), Editors: f.Editors.Clean(), Readers: f.Readers.Clean(), Hidden: f.Hidden,
	}
}

// cleanParts copies the parts with people of their own, each cleaned.
func cleanParts(parts map[string]PartPeople) map[string]PartPeople {
	if len(parts) == 0 {
		return nil
	}
	out := make(map[string]PartPeople, len(parts))
	for part, people := range parts {
		out[part] = people.Clean()
	}
	return out
}

// CleanPart is the path of a part a definition or a request names (relative to the root of the site, such as
// /careers, /imprint.yaml or /media/logo.svg), cleaned: a folder, a page or a file of the site, not its root, and not
// the metadata of a file, which go with the file (see partsOf).
func CleanPart(raw string) (string, error) {
	clean, err := resource.Clean(raw)
	switch {
	case err != nil || !strings.HasPrefix(raw, "/") || strings.Contains(raw+"/", "/../"):
		return "", fmt.Errorf("invalid part %q (a folder, a page or a file of the site, such as /careers, "+
			"/imprint.yaml or /media/logo.svg)", raw)
	case clean == "/":
		return "", fmt.Errorf("/ is the site itself; its people are its managers and its editors")
	case strings.Contains(strings.ToLower(clean)+"/", "/"+model.MetaDir+"/"):
		return "", fmt.Errorf("%s holds metadata, which go with their files: name the file or the folder", clean)
	}
	return clean, nil
}

// normalizeParts checks the parts with people of their own and keeps each under its cleaned path (see CleanPart),
// named once, with people. Paths compare without regard to case, as a disk may.
func (s *Site) normalizeParts() error {
	if len(s.Parts) == 0 {
		s.Parts, s.parts = nil, nil
		return nil
	}
	cleaned := make(map[string]PartPeople, len(s.Parts))
	s.parts = make(map[string]PartPeople, len(s.Parts))
	for _, part := range s.PartPaths() {
		people := s.Parts[part]
		clean, err := CleanPart(part)
		switch {
		case err != nil:
			return fmt.Errorf("parts: %w", err)
		case people.Empty():
			return fmt.Errorf("parts: %s names nobody", clean)
		case !people.Readers.Empty() && !people.Hidden:
			return fmt.Errorf("parts: %s names readers, but is not hidden: everybody reads it (hidden: true)", clean)
		}
		key := strings.ToLower(clean)
		if _, twice := s.parts[key]; twice {
			return fmt.Errorf("parts: %s is named twice", clean)
		}
		cleaned[clean] = people.Clean()
		s.parts[key] = cleaned[clean]
	}
	s.Parts = cleaned
	return nil
}

// PartPaths are the parts with people of their own, in order.
func (s *Site) PartPaths() []string {
	out := make([]string, 0, len(s.Parts))
	for part := range s.Parts {
		out = append(out, part)
	}
	sort.Strings(out)
	return out
}

// PartAt is the part with people of its own at a path of the site (relative to its root), without regard to case:
// the path as the definition names it and its people; "" where none is there.
func (s *Site) PartAt(rel string) (string, PartPeople) {
	key := strings.ToLower(rel)
	for _, part := range s.PartPaths() {
		if strings.ToLower(part) == key {
			return part, s.Parts[part]
		}
	}
	return "", PartPeople{}
}

// partsOf are the parts with people of their own that hold the path of the site rel (relative to its root): the
// folders around it and what lies there itself, the outermost first. The metadata of a file (see model.MetaFileOf)
// belong to the file.
func (s *Site) partsOf(rel string) []PartPeople {
	if len(s.parts) == 0 {
		return nil
	}
	subject := strings.ToLower(rel)
	if dir, name := path.Split(subject); path.Base(dir) == model.MetaDir && name != model.FolderMetaFile &&
		strings.HasSuffix(name, ".yaml") {
		subject = path.Join(path.Dir(path.Clean(dir)), strings.TrimSuffix(name, ".yaml"))
	}
	var out []PartPeople
	for at := subject; at != "/" && at != "."; at = path.Dir(at) {
		if people, ok := s.parts[at]; ok {
			out = append(out, people)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// HasHidden says whether the site has a hidden part (see PartPeople.Hidden).
func (s *Site) HasHidden() bool {
	for _, people := range s.parts {
		if people.Hidden {
			return true
		}
	}
	return false
}

// Sees says whether who sees what lies at a path of the site on the editorial server, as far as its hidden parts
// decide (whether they see the site at all, Admits says): outside every hidden part, everybody; inside one, those who
// run the site, and of every hidden part that holds the path its people and the managers of the parts around it.
// Nobody (who is nil: the server itself) sees everything; a path outside the site is not its to decide.
func (s *Site) Sees(who *authz.Principal, resourcePath string) bool {
	rel, ok := s.rel(resourcePath)
	return !ok || s.seesRel(who, rel)
}

// seesRel is Sees for a path relative to the root of the site.
func (s *Site) seesRel(who *authz.Principal, rel string) bool {
	if who == nil || !s.HasHidden() {
		return true
	}
	parts := s.partsOf(rel)
	if !slices.ContainsFunc(parts, func(people PartPeople) bool { return people.Hidden }) || s.runs(who) {
		return true
	}
	for i, people := range parts {
		if people.Hidden && !people.Includes(who) && !managesAny(parts[:i], who) {
			return false
		}
	}
	return true
}

// managesAny says whether who is a manager of one of the parts.
func managesAny(parts []PartPeople, who *authz.Principal) bool {
	return slices.ContainsFunc(parts, func(people PartPeople) bool { return people.Managers.Includes(who) })
}

// SeesAddress says whether who sees the page or file at an address of the site (see Sees): a page at /board/minutes
// lies at /board/minutes.yaml, or is a folder's at /board/minutes/index.yaml; a file at its own path.
func (s *Site) SeesAddress(who *authz.Principal, address string) bool {
	if who == nil || !s.HasHidden() {
		return true
	}
	address = path.Clean("/" + address)
	for _, rel := range []string{address + ".yaml", path.Join(address, "index.yaml"), address} {
		if !s.seesRel(who, rel) {
			return false
		}
	}
	return true
}

// concealsWithin says whether the path of the site rel (relative to its root) is or holds a hidden part who does not
// see (see Sees): what works on all of it would not see all of it.
func (s *Site) concealsWithin(who *authz.Principal, rel string) bool {
	if who == nil || !s.HasHidden() {
		return false
	}
	for _, part := range s.PartsWithin(rel) {
		if !s.seesRel(who, part) {
			return true
		}
	}
	return false
}

// HidesFrom says whether the site has a hidden part who does not see (see Sees).
func (s *Site) HidesFrom(who *authz.Principal) bool { return s.concealsWithin(who, "/") }

// SeenHidden names the hidden parts of the site who sees (see Sees), in order: what a render whose lists leave out
// the others was made for (see pipeline.Cache); "" where the site has none.
func (s *Site) SeenHidden(who *authz.Principal) string {
	if !s.HasHidden() {
		return ""
	}
	var seen []string
	for _, part := range s.PartPaths() {
		if s.Parts[part].Hidden && s.seesRel(who, part) {
			seen = append(seen, part)
		}
	}
	return "hidden:" + strings.Join(seen, ",")
}

// ManagesPart says whether who is a manager of a part of the site at a path (relative to its root) or of a folder
// around it.
func (s *Site) ManagesPart(who *authz.Principal, rel string) bool {
	if !who.Reaches(s.Name) {
		return false
	}
	for _, people := range s.partsOf(rel) {
		if people.Managers.Includes(who) {
			return true
		}
	}
	return false
}

// inParts says whether who is one of the people of a part of the site.
func (s *Site) inParts(who *authz.Principal) bool {
	for _, people := range s.parts {
		if people.Includes(who) {
			return true
		}
	}
	return false
}

// runs says whether who decides over all of the site: an administrator, or a manager of a site with people of its own.
func (s *Site) runs(who *authz.Principal) bool {
	return who.Has(roleAdmin) || s.Restricted() && s.Managers.Includes(who)
}

// Changes says whether who changes what lies at a path of the site, as far as the people of the site and of its
// parts decide (whether they may edit at all, their role editor says): those who run the site (see runs), and the
// managers of every part with people of its own that holds the path. Within such a part, only the editors of the
// innermost besides them: not the editors of the site or of a folder around it, nor anybody else whose role editor
// would count. Outside every such part, whoever the site admits as its people (see Admits), but those it admits only
// for a part. Nobody changes what they do not see (see Sees).
func (s *Site) Changes(who *authz.Principal, resourcePath string) bool {
	rel, ok := s.rel(resourcePath)
	switch {
	case !ok || !s.Admits(who) || !s.seesRel(who, rel):
		return false
	case s.runs(who):
		return true
	}
	parts := s.partsOf(rel)
	for _, people := range parts {
		if people.Managers.Includes(who) {
			return true
		}
	}
	if len(parts) > 0 {
		return parts[len(parts)-1].Editors.Includes(who)
	}
	return !s.Restricted() || s.Editors.Includes(who)
}

// PublishesAt says whether who publishes what lies at a path of the site: within a part with people of its own, those
// who run the site (see runs) and the managers of every such part that holds it; outside every such part, whoever
// publishes the site (see Publishes). With an API token limited to some sites, only in one of them. Nobody publishes
// what they do not see (see Sees).
func (s *Site) PublishesAt(who *authz.Principal, resourcePath string) bool {
	rel, ok := s.rel(resourcePath)
	if !ok || !who.Reaches(s.Name) || !s.seesRel(who, rel) {
		return false
	}
	parts := s.partsOf(rel)
	if len(parts) == 0 {
		return s.Publishes(who)
	}
	if s.runs(who) {
		return true
	}
	for _, people := range parts {
		if people.Managers.Includes(who) {
			return true
		}
	}
	return false
}

// PublishesSome says whether who publishes anything of the site: all of it (see Publishes), or a part they manage.
func (s *Site) PublishesSome(who *authz.Principal) bool {
	if s.Publishes(who) {
		return true
	}
	if !who.Reaches(s.Name) {
		return false
	}
	for _, people := range s.parts {
		if people.Managers.Includes(who) {
			return true
		}
	}
	return false
}

// withholds says whether the folder dir holds a part of the site with people of its own that who does not publish
// (see PublishesAt).
func (s *Site) withholds(who *authz.Principal, dir string) bool {
	for _, part := range s.PartPaths() {
		if inside := path.Join(s.Root, part); holdsPath(dir, inside) && !s.PublishesAt(who, inside) {
			return true
		}
	}
	return false
}

// publishesWithin says whether the folder dir holds a part of the site with people of its own that who publishes
// (see PublishesAt).
func (s *Site) publishesWithin(who *authz.Principal, dir string) bool {
	for _, part := range s.PartPaths() {
		if inside := path.Join(s.Root, part); holdsPath(dir, inside) && s.PublishesAt(who, inside) {
			return true
		}
	}
	return false
}

// PartsWithin are the parts with people of their own (relative to the root of the site) that the path of the site
// rel is or holds, in order: what goes along when it moves (see admin/relocate_api.go).
func (s *Site) PartsWithin(rel string) []string {
	var out []string
	for _, part := range s.PartPaths() {
		if strings.EqualFold(part, rel) || holdsPath(rel, part) {
			out = append(out, part)
		}
	}
	return out
}

// holdsPath says whether the folder dir holds the path p, without regard to case.
func holdsPath(dir, p string) bool {
	return dir == "/" || strings.HasPrefix(strings.ToLower(p), strings.ToLower(dir)+"/")
}
