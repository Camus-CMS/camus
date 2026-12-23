package render

import (
	"bytes"
	"encoding/json"
	"html"
)

// EditorScripts are the scripts InjectEditor puts into a page: the texts of the editorial UI in the language chosen,
// its icons, the keyboard kept in an open dialog, the texts of the check of accessibility, the words that say whether a
// page is live, the inline marks of running text, its blocks, the passages comments are on, what the AI service can do
// with a text and the editor of the blocks (which the form editor of the editorial UI has too), dragging with the
// pointer, the folders of a list of files and the dialog that adds a content element (which the form has too), then the
// editor itself (with the rule of a recurring event and the input for tags of the form, which the small form of the
// values shows), in the order its parts take from each other (see ui/web/inline/core.js): inline.js starts it, the
// content elements come last.
const EditorScripts = `<script src="/_camus/ui/lang.js" defer></script>` +
	`<script src="/_camus/ui/js/i18n.js" defer></script>` +
	`<script src="/_camus/ui/js/icons.js" defer></script>` +
	`<script src="/_camus/ui/js/datefield.js" defer></script>` +
	`<script src="/_camus/ui/js/dialogs.js" defer></script>` +
	`<script src="/_camus/ui/js/accessibility.js" defer></script>` +
	`<script src="/_camus/ui/js/live-state.js" defer></script>` +
	`<script src="/_camus/ui/js/markup.js" defer></script>` +
	`<script src="/_camus/ui/js/textblocks.js" defer></script>` +
	`<script src="/_camus/ui/js/runs.js" defer></script>` +
	`<script src="/_camus/ui/js/passages.js" defer></script>` +
	`<script src="/_camus/ui/js/writing.js" defer></script>` +
	`<script src="/_camus/ui/js/blockeditor.js" defer></script>` +
	`<script src="/_camus/ui/js/drag.js" defer></script>` +
	`<script src="/_camus/ui/js/filetree.js" defer></script>` +
	`<script src="/_camus/ui/js/uploads.js" defer></script>` +
	`<script src="/_camus/ui/js/elementpicker.js" defer></script>` +
	`<script src="/_camus/ui/inline/core.js" defer></script>` +
	`<script src="/_camus/ui/inline/place.js" defer></script>` +
	`<script src="/_camus/ui/inline/devices.js" defer></script>` +
	`<script src="/_camus/ui/inline/runs.js" defer></script>` +
	`<script src="/_camus/ui/inline/drafts.js" defer></script>` +
	`<script src="/_camus/ui/inline/accessibility.js" defer></script>` +
	`<script src="/_camus/ui/inline/ui-dialog.js" defer></script>` +
	`<script src="/_camus/ui/inline/publish.js" defer></script>` +
	`<script src="/_camus/ui/inline/bar.js" defer></script>` +
	`<script src="/_camus/ui/inline/presence.js" defer></script>` +
	`<script src="/_camus/ui/inline/texttools.js" defer></script>` +
	`<script src="/_camus/ui/inline/text.js" defer></script>` +
	`<script src="/_camus/ui/js/repeat-rule.js" defer></script>` +
	`<script src="/_camus/ui/js/field-rules.js" defer></script>` +
	`<script src="/_camus/ui/js/taginput.js" defer></script>` +
	`<script src="/_camus/ui/inline/media.js" defer></script>` +
	`<script src="/_camus/ui/inline/describe.js" defer></script>` +
	`<script src="/_camus/ui/inline/values.js" defer></script>` +
	`<script src="/_camus/ui/inline/settings.js" defer></script>` +
	`<script src="/_camus/ui/inline/comments.js" defer></script>` +
	`<script src="/_camus/ui/inline/write.js" defer></script>` +
	`<script src="/_camus/ui/inline/image.js" defer></script>` +
	`<script src="/_camus/ui/inline/references.js" defer></script>` +
	`<script src="/_camus/ui/inline/entries.js" defer></script>` +
	`<script src="/_camus/ui/inline/blocks.js" defer></script>` +
	`<script src="/_camus/ui/inline.js" defer></script>` +
	`<script src="/_camus/ui/inline/elements.js" defer></script>`

// EditInfo describes the page for direct editing in the browser.
type EditInfo struct {
	Path string `json:"path"` // resource path of the model
	Site string `json:"site"` // name of the site
	// Title: the title of the page as rendered, which the dialogs of the page name it by.
	Title string `json:"title,omitempty"`
	// type of the page as rendered (of the draft, if it shows one): the editor reads its field definitions
	Type    string `json:"type"`
	Version string `json:"version"` // version of the file at the time of rendering (conflict detection)
	Active  bool   `json:"active"`  // false: view without editing, only the button to switch it on appears
	// The editor's draft of the page (see package draft). Draft: there is one; the page shows it (with and without
	// editing) and Version is its version. Saved: the saved page is shown instead, to compare (nothing is editable
	// then). Stale: the page was saved since the draft began, so saving the draft would replace that.
	Draft bool `json:"draft,omitempty"`
	Saved bool `json:"saved,omitempty"`
	Stale bool `json:"stale,omitempty"`
	// Undo, Redo: how many changes of the draft can be undone and done again (see draft.Steps).
	Undo int `json:"undo,omitempty"`
	Redo int `json:"redo,omitempty"`
	// Locked: the page is not the editor's to change (the people of its part or of its site keep them out, see
	// site.Site.Changes); it is shown without editing, and a note says why.
	Locked bool `json:"locked,omitempty"`
	// Publishes: the editor publishes the pages of the site (see site.Site.Publishes); if not, they submit them for
	// approval, as everybody does where one is required (which GET /_camus/api/me says).
	Publishes bool `json:"publishes,omitempty"`
	// Partial: the site has hidden parts the editor does not see (see site.Site.HidesFrom); the lists and links of the
	// page leave them out, and a note says so.
	Partial bool `json:"partial,omitempty"`
}

// InjectEditor adds the editing mode to an already rendered HTML page: stylesheet in the <head>, metadata and scripts
// before </body> (the languages of the editorial UI, then the editor). That is independent of the theme; which places
// are editable is only determined by the markers of the theme (Env.Field).
func InjectEditor(page []byte, info EditInfo) []byte {
	meta, _ := json.Marshal(info)
	css := []byte(`<link rel="stylesheet" href="/_camus/ui/inline.css">`)
	js := []byte(`<meta name="camus-edit" content="` + html.EscapeString(string(meta)) + `">` + EditorScripts)

	if i := bytes.Index(bytes.ToLower(page), []byte("</head>")); i >= 0 {
		page = append(page[:i], append(append([]byte{}, css...), page[i:]...)...)
	} else {
		page = append(append([]byte{}, css...), page...)
	}
	if i := bytes.LastIndex(bytes.ToLower(page), []byte("</body>")); i >= 0 {
		return append(page[:i], append(append([]byte{}, js...), page[i:]...)...)
	}
	return append(page, js...)
}
