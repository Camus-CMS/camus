package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/camus-cms/camus"
	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/ai/help"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/plugin"
)

// The help assistant of the editorial UI (see package ai/help), switched on by the configuration (ai.help):
//
//	POST /_camus/api/ai/help  {"question", "history": [{"role", "text"}], "lang", "where": {"view", "site",
//	     "path", "type", "problems"}, "scope"}  → application/x-ndjson, a line at a time as the answer is written:
//	     {"sources": [{"title", "anchor"}], "pages": [{"title", "path"}]} (the sections of the handbook and the pages
//	     of the site it answers from), {"delta": "…"} for each piece of the answer, and at the end {"done": true}, or
//	     {"error": "…"} when the service fails while it answers
//
// The scope "operations" (administrators only) answers about setting Camus up, running and extending it from every
// document of Camus, those on setting it up and running it first; the default, "editing", from the editorial handbook,
// and where the site the editor works on asks for it (ai: [help]), from what it knows of the site as well (see
// ai_help_site.go). Where the
// site asks for it (ai: [create]), the assistant makes a page when the editor tells it to (see ai_create.go); where it
// asks for the tools (ai: [tools]), the assistant works with the tools of the MCP server instead, on the site: it reads
// and changes its pages, each change once the editor has allowed it (see ai_tools.go). The conversation stays in the
// browser: each question brings the turns before it along.

var (
	errNoHelp         = errors.New("the help assistant is not switched on")
	errOperationsHelp = errors.New("questions about running Camus are for administrators")
)

type helpRequest struct {
	Question string      `json:"question"`
	History  []help.Turn `json:"history"`
	Lang     string      `json:"lang"` // of the UI
	Where    help.Where  `json:"where"`
	// Scope: editing (the handbook, the default) or operations (every document of Camus; administrators only)
	Scope string `json:"scope"`
	// Proposal: the page the assistant proposed last, which the editor has not created yet; Asked: the message answers
	// the question the assistant asked about a page instead (see ai_create.go)
	Proposal *pageProposal `json:"proposal"`
	Asked    bool          `json:"asked"`
	// Steps: what the assistant did with the tools since the question, as the answer that waits for the editor gave
	// them; Decision: whether the tool it waits for may run (see ai_tools.go)
	Steps    []plugin.AIMessage `json:"steps"`
	Decision *toolDecision      `json:"decision"`
}

// maxQuestion is the longest question the help takes (characters); the model reads the first 4000 of it, the search
// of the documents the first 1000 (see help.Query). The field of the panel takes no more either.
const maxQuestion = 10_000

// What a question gets of the documents, by its scope: so many sections, and about so many characters together.
var helpShare = map[string]struct{ sections, budget int }{
	help.Editing:    {6, 9000},
	help.Operations: {8, 14000},
}

// What a question gets of the handbook where the assistant works with the tools: less, for the model reads the prompt
// again in every round of them, and what it is to know of the site its tools tell it.
const toolSections, toolBudget = 4, 6000

// What a question gets of the pages of a site that asks for it: so many, and about so many characters together.
const sitePages, sitePagesBudget = 4, 5000

// handbookIndexes are the indexes of the documents, made once per scope and language.
type handbookIndexes struct {
	mu      sync.Mutex
	indexes map[string]*help.Index
}

func (h *handbookIndexes) of(scope, lang string) *help.Index {
	if lang != "de" {
		lang = "en"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.indexes == nil {
		h.indexes = map[string]*help.Index{}
	}
	key := scope + "/" + lang
	if h.indexes[key] == nil {
		sources := []help.Source{{Markdown: camus.Handbook(lang)}}
		if scope == help.Operations {
			sources = nil
			for _, doc := range camus.Guides(lang) {
				source := help.Source{Name: doc.Name, Markdown: doc.Markdown, Weight: doc.Weight}
				sources = append(sources, source)
			}
		}
		h.indexes[key] = help.New(sources...)
	}
	return h.indexes[key]
}

func (a *API) aiHelp(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	if a.AI == nil || !a.AIHelp {
		writeErr(w, http.StatusForbidden, errNoHelp)
		return
	}
	var in helpRequest
	// the steps of the tools hold what they read: pages, lists of them (see maxToolResult)
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	if strings.TrimSpace(in.Question) == "" {
		writeErr(w, http.StatusBadRequest, errors.New("ask a question"))
		return
	}
	if utf8.RuneCountInString(in.Question) > maxQuestion {
		writeErr(w, http.StatusRequestEntityTooLarge, errors.New("the question is too long"))
		return
	}
	switch in.Scope {
	case "", help.Editing:
		in.Scope = help.Editing
	case help.Operations:
		if !who.Has(RoleAdmin) {
			writeErr(w, http.StatusForbidden, errOperationsHelp)
			return
		}
	default:
		writeErr(w, http.StatusBadRequest, errors.New(`"scope" must be "editing" or "operations"`))
		return
	}
	// the language of the question, which the documents are searched in and the answer is written in; that of the UI
	// where the question does not say
	lang := help.Language(in.Question, in.Lang)
	question := help.Question{Text: in.Question, History: in.History, Lang: lang, Where: in.Where, Scope: in.Scope}
	contentSite := a.sites().Site(in.Where.Site)
	if contentSite != nil && !contentSite.Admits(who) {
		a.fail(w, r, errUnknownSite)
		return
	}
	functions := a.aiFunctions(contentSite)
	tools := in.Scope == help.Editing && slices.Contains(functions, ai.Tools) && a.routes != nil
	if (in.Steps != nil || in.Decision != nil) && !tools {
		writeErr(w, http.StatusBadRequest, errors.New("the help assistant works with no tools on this site"))
		return
	}
	if !tools && in.Scope == help.Editing && slices.Contains(functions, ai.Create) {
		question.Creates = true
		told := in.Proposal != nil || in.Asked || help.Instruction(in.Question)
		if told && a.proposePage(w, r, who, contentSite, in, question) {
			return
		}
	}
	query := help.Query(question)
	share := helpShare[in.Scope]
	if tools {
		share.sections, share.budget = toolSections, toolBudget
	}
	handbook := a.handbooks.of(in.Scope, lang)
	var sections []help.Section
	if in.Scope == help.Editing && slices.Contains(functions, ai.Help) {
		known, err := a.knowledgeOf(r.Context(), contentSite, lang)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		// with the tools, the outline of the site: its pages are what the tools list, search and read
		question.Site = &help.Site{Map: known.Outline}
		if !tools {
			question.Site = &help.Site{Map: known.Map, Pages: known.Pages.Search(query, sitePages, sitePagesBudget)}
		}
		sections = handbook.SearchTerms(help.HandbookTerms(query, lang, known.Types), share.sections, share.budget)
	} else {
		sections = handbook.Search(query, share.sections, share.budget)
	}
	lines := &helpLines{w: w, first: map[string]any{"sources": sections}}
	if question.Site != nil && !tools {
		lines.first["pages"] = question.Site.Pages
	}
	if tools {
		a.answerWithTools(w, r, who, contentSite, in, question, sections, lines)
		return
	}
	a.allowLong(w, 1)
	use := ai.Use{User: who.User, Function: ai.Help, Site: in.Where.Site, Path: in.Where.Path}
	_, err := a.AI.Stream(r.Context(), use, plugin.AIRequest{Messages: help.Messages(question, sections)},
		func(delta string) error { return lines.send(map[string]string{"delta": delta}) })
	if err != nil {
		lines.fail(w, r, a, err)
		return
	}
	_ = lines.send(map[string]bool{"done": true})
}
