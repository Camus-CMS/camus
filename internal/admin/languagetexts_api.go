package admin

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/resource"
)

// Translating Camus in the editorial UI (see langpack/translate.go): whoever may translate a language reads the texts
// of Camus, each with what the language has for it and what another language has beside it, and saves them one by one
// into the pack of the language in the working tree, /languages/<code>; language.yaml and formats.yaml go as a whole.
// The editorial server takes every save at once, the live sites with the next publish, as with a pack uploaded. The
// journal records every save with its person (Guarded), the audit every request that writes.
//
// Who translates: administrators every language; the role translator every one but English, the source of the texts;
// translator-<code>, the code in lower case (translator-fr, translator-pt-br), that one language. A role of a group or
// of a claim of a provider counts as well (see authz.Principal.Has).

// RoleTranslator translates Camus into every language (see mayTranslate).
const RoleTranslator = "translator"

// roleLanguages is the role editor, or a role that translates a language: who may see the languages of Camus.
const roleLanguages = "editor or translator"

// translationLimit is the most a request that saves a text, the formats or language.yaml may send.
const translationLimit = 256 << 10

// mayTranslate says whether who may translate Camus into the language code.
func mayTranslate(who *authz.Principal, code string) bool {
	if who == nil || who.MustChangePassword || code == "en" || !langpack.ValidCode(code) {
		return false
	}
	return who.Has(RoleTranslator) || who.Has(RoleTranslator+"-"+strings.ToLower(code))
}

// translates says what who may translate: every language (all), or those of their roles translator-<code> (the codes
// in lower case); nil without any.
func translates(who *authz.Principal) (all bool, codes []string) {
	if who == nil || who.MustChangePassword {
		return false, nil
	}
	if who.Has(RoleTranslator) {
		return true, nil
	}
	for _, role := range who.Roles {
		if code, ok := strings.CutPrefix(role, RoleTranslator+"-"); ok && code != "" && code != "en" {
			codes = append(codes, code)
		}
	}
	slices.Sort(codes)
	return false, slices.Compact(codes)
}

// translationStatus says in /me what the user may translate: all, or the languages by their codes in lower case; null
// for nothing.
func translationStatus(who *authz.Principal) map[string]any {
	all, codes := translates(who)
	if !all && len(codes) == 0 {
		return nil
	}
	if codes == nil {
		codes = []string{}
	}
	return map[string]any{"all": all, "languages": codes}
}

func (a *API) registerLanguageTexts(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/languages/{code}/texts", a.need(roleLanguages, a.translationTexts))
	mux.HandleFunc("PUT /_camus/api/languages/{code}/texts/{part}", a.needTree(roleLanguages, a.translateText))
	mux.HandleFunc("GET /_camus/api/languages/{code}/formats", a.need(roleLanguages, a.translationFormats))
	mux.HandleFunc("PUT /_camus/api/languages/{code}/formats", a.needTree(roleLanguages, a.translateFormats))
	mux.HandleFunc("PUT /_camus/api/languages/{code}/info", a.needTree(roleLanguages, a.translateInfo))
}

// translatable answers a request about a language who may not translate (403) or that is no code (400); false then.
func translatable(w http.ResponseWriter, who *authz.Principal, code string) bool {
	switch {
	case !langpack.ValidCode(code):
		writeErr(w, http.StatusBadRequest, errors.New("invalid language code (like fr or pt-BR)"))
	case code == "en":
		writeMessage(w, http.StatusBadRequest, "English is the language the texts of Camus are written in.")
	case !mayTranslate(who, code):
		writeErr(w, http.StatusForbidden, errors.New("you may not translate this language"))
	default:
		return true
	}
	return false
}

// translationTexts: GET /languages/{code}/texts?part=editorial&reference=de, the texts of Camus in a part (editorial
// by default) with what the language has for each and what the reference language has beside it, how much of each
// part the language translates, the plural categories of its forms, and what of its pack was left out.
func (a *API) translationTexts(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	code := r.PathValue("code")
	if !translatable(w, who, code) {
		return
	}
	part := langpack.Part(r.URL.Query().Get("part"))
	if part == "" {
		part = langpack.Editorial
	}
	if !slices.Contains(langpack.Parts, part) {
		writeErr(w, http.StatusBadRequest, errors.New("no part of a language pack"))
		return
	}
	reference := r.URL.Query().Get("reference")
	if reference != "" && !langpack.ValidCode(reference) {
		writeErr(w, http.StatusBadRequest, errors.New("invalid language code of the reference"))
		return
	}
	set := a.languages()
	pack := set.Pack(code)
	info, problems, formats := langpack.Info{Code: code}, []string{}, false
	if pack != nil {
		info, formats = pack.Info, pack.Formats != nil
		problems = append(problems, pack.Problems...)
	} else {
		pack = &langpack.Pack{}
	}
	parts := map[string][2]int{}
	for part, counts := range langpack.CoverageOf(pack) {
		parts[string(part)] = counts
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code": code, "info": info, "dir": langpack.Direction(code), "forms": langpack.Forms(code),
		"exists": set.Pack(code) != nil, "part": part, "parts": parts, "formats": formats, "problems": problems,
		"reference": reference, "texts": set.Entries(code, part, reference),
	})
}

// textChange is a text a translator saves: its key, the translation (a string, its forms, or null to take it away),
// and the translation they started from, which must still be the one the language has.
type textChange struct {
	Key  string `json:"key"`
	Text any    `json:"text"`
	Was  any    `json:"was"`
}

// translateText: PUT /languages/{code}/texts/{part} saves one text into the pack of the language, which it makes where
// the language has none of its own yet but is built in. 409: somebody else changed the text meanwhile (the answer has
// theirs); 422: the translation would be left out (a placeholder lost, forms that are no plural categories).
func (a *API) translateText(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	code, part := r.PathValue("code"), langpack.Part(r.PathValue("part"))
	if !translatable(w, who, code) {
		return
	}
	if !slices.Contains(langpack.Parts, part) {
		writeErr(w, http.StatusNotFound, errors.New("no part of a language pack"))
		return
	}
	var change textChange
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, translationLimit)).Decode(&change); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	text, err := langpack.TextOf(change.Text)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	was, err := langpack.TextOf(change.Was)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := langpack.CheckText(part, change.Key, text); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	a.translating.Lock()
	defer a.translating.Unlock()
	set := a.languages()
	var current langpack.Text
	if pack := set.Pack(code); pack != nil {
		current = pack.Texts[part][change.Key]
	}
	if !sameText(current, was) {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "Somebody else changed this text meanwhile.", "text": nullText(current),
		})
		return
	}
	folder := path.Join(langpack.Dir, code)
	if !a.packFolder(w, r, set, folder, code) {
		return
	}
	file := path.Join(folder, part.File())
	data, err := a.readTree(r, file)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	data, err = langpack.SetText(data, part, change.Key, text)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	if err := a.Guarded.Put(r.Context(), file, data); err != nil {
		a.fail(w, r, err)
		return
	}
	langpack.Forget()
	coverage := [2]int{0, 0}
	saved := text
	if pack := a.languages().Pack(code); pack != nil {
		coverage, saved = langpack.CoverageOf(pack)[part], pack.Texts[part][change.Key]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"key": change.Key, "text": nullText(saved), "translated": coverage[0], "total": coverage[1],
	})
}

// packFolder makes sure the language has a pack of its own in the working tree: one built in gets a folder with its
// language.yaml; for any other the translator names it first (see translateInfo), so 409 without one. false: answered.
func (a *API) packFolder(w http.ResponseWriter, r *http.Request, set *langpack.Set, folder, code string) bool {
	manifest := path.Join(folder, langpack.Manifest)
	switch exists, err := a.Guarded.Exists(r.Context(), manifest); {
	case err != nil:
		a.fail(w, r, err)
		return false
	case exists:
		return true
	}
	builtin := langpack.Builtin().Pack(code)
	if builtin == nil || set.Pack(code) == nil {
		writeJSON(w, http.StatusConflict, map[string]string{
			"error": "The language has no pack yet: give it its name first.", "code": "no_pack",
		})
		return false
	}
	data, err := builtin.Info.YAML()
	if err == nil {
		err = a.Guarded.Put(r.Context(), manifest, data)
	}
	if err != nil {
		a.fail(w, r, err)
		return false
	}
	return true
}

// readTree reads a file of the working tree; nil where there is none.
func (a *API) readTree(r *http.Request, file string) ([]byte, error) {
	found, err := a.Guarded.Get(r.Context(), file)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return found.Data, nil
}

func sameText(one, other langpack.Text) bool {
	return one.Plain == other.Plain && maps.Equal(one.Forms, other.Forms)
}

// nullText is a text as the UI takes it: a string, its forms, or null for none.
func nullText(text langpack.Text) any {
	if text.Empty() {
		return nil
	}
	return text.Value()
}

// translationFormats: GET /languages/{code}/formats, formats.yaml of the language as its pack has it, else as the
// language writes dates and numbers now (built in), else as English does, to adapt (own: the language has formats of
// its own).
func (a *API) translationFormats(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	code := r.PathValue("code")
	if !translatable(w, who, code) {
		return
	}
	set := a.languages()
	data, err := a.readTree(r, path.Join(langpack.Dir, code, langpack.FormatsFile))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	own := data != nil
	if !own {
		if data, own, err = set.FormatsOf(code); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	problems := langpack.CheckFormats(data)
	if problems == nil {
		problems = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"yaml": string(data), "own": own, "problems": problems})
}

// translateFormats: PUT /languages/{code}/formats with {"yaml": …}, formats.yaml as a whole; one that is not complete
// is refused with its problems (422), since Camus would leave it out; an empty one takes the formats away, and the
// language writes dates as its base language or English does.
func (a *API) translateFormats(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	code := r.PathValue("code")
	if !translatable(w, who, code) {
		return
	}
	var in struct {
		YAML string `json:"yaml"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, translationLimit)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	a.translating.Lock()
	defer a.translating.Unlock()
	folder := path.Join(langpack.Dir, code)
	file := path.Join(folder, langpack.FormatsFile)
	if strings.TrimSpace(in.YAML) == "" {
		if err := a.Guarded.Delete(r.Context(), file); err != nil && !errors.Is(err, resource.ErrNotFound) {
			a.fail(w, r, err)
			return
		}
		langpack.Forget()
		writeJSON(w, http.StatusOK, map[string]any{"own": false})
		return
	}
	if problems := langpack.CheckFormats([]byte(in.YAML)); len(problems) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": "The formats are not complete: Camus would leave them out.", "problems": problems,
		})
		return
	}
	if !a.packFolder(w, r, a.languages(), folder, code) {
		return
	}
	if err := a.Guarded.Put(r.Context(), file, []byte(in.YAML)); err != nil {
		a.fail(w, r, err)
		return
	}
	langpack.Forget()
	writeJSON(w, http.StatusOK, map[string]any{"own": true})
}

// translateInfo: PUT /languages/{code}/info with the fields of language.yaml (the code is that of the address): it
// starts the pack of a language (201), or changes what it says of itself, its name above all (200). 422: a field is
// wrong (no name, a version that is none).
func (a *API) translateInfo(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	code := r.PathValue("code")
	if !translatable(w, who, code) {
		return
	}
	var info langpack.Info
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, translationLimit)).Decode(&info); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	info.Code = code
	data, err := info.YAML()
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	a.translating.Lock()
	defer a.translating.Unlock()
	manifest := path.Join(langpack.Dir, code, langpack.Manifest)
	exists, err := a.Guarded.Exists(r.Context(), manifest)
	if err == nil {
		err = a.Guarded.Put(r.Context(), manifest, data)
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	langpack.Forget()
	status := http.StatusOK
	if !exists {
		status = http.StatusCreated
		a.Log.InfoContext(r.Context(), "language pack started", "language", code, "user", who.User)
	}
	writeJSON(w, status, info)
}
