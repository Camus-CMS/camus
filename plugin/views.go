package plugin

// The views of a plugin (Manifest.Views): pages of its own in the editorial UI, for a site that uses it, and cards on
// the dashboard, which the plugin describes as data and Camus draws. No code of a plugin runs in the browsers of the
// editors: a view is a list of blocks of a few kinds (Block), which the UI shows with its own elements, in its colors,
// as it shows everything else. Their texts are text, never HTML; their links lead to another view of the plugin, to a
// page of the site in the editor, or out of Camus with https or http, in a tab of their own. What people can do there
// are the actions of the plugin (Manifest.Actions; ContextView for those of the views alone), which Camus checks and
// starts as any other: for whom the action names, with its question and its fields.
//
// Camus asks the plugin for a view whenever somebody opens it (POST PathViews + its name, ViewRequest → ViewResult),
// and for its card whenever the dashboard shows it (ViewRequest.Card): the plugin answers as things stand then, from
// its store, say, or from a service it reaches; Camus keeps nothing of it. What does not fit the limits below, or names
// a view or an action the plugin does not have, Camus leaves out, as it does a block of a kind it does not know.

// PathViews is where a plugin answers for its views: + the name of the view.
const PathViews = "/v1alpha1/views/"

// The limits of a view: what goes beyond them Camus leaves out.
const (
	MaxViews      = 20   // views of a plugin
	MaxBlocks     = 100  // blocks of a view
	MaxLines      = 500  // items of a list, rows of a table
	MaxColumns    = 12   // columns of a table
	MaxFigures    = 12   // figures of a block
	MaxLinks      = 20   // links of a block
	MaxButtons    = 10   // buttons of a block, of an item or of a row
	MaxParams     = 10   // parameters of a link or a button
	MaxText       = 2000 // characters of a text or a notice
	MaxShortText  = 300  // characters of any other text (a heading, a label, a cell, a value)
	MaxCardBlocks = 5    // blocks of a card
	MaxCardLines  = 5    // items or rows of a list or a table on a card, which has no forms
	MaxParamValue = 200  // characters of the value of a parameter
)

// View is a page of the plugin in the editorial UI, for a site that uses it: under Plugins, with an address of its
// own, and on the dashboard as a card where it says so.
type View struct {
	Name        string `json:"name"`  // small letters, digits, "_" and "-"
	Label       string `json:"label"` // its title ("Spam caught")
	Description string `json:"description,omitempty"`
	// Role is who sees it, in the site (RoleEditor, the default, RolePublisher, RoleAdmin).
	Role string `json:"role,omitempty"`
	// Card: the dashboard shows it as a card as well, for each site the person works in that uses the plugin; Camus
	// asks for it with ViewRequest.Card, and the title of the card leads to the view.
	Card bool `json:"card,omitempty"`
}

// ViewRequest asks for a view, or for its card.
type ViewRequest struct {
	View string `json:"view"`
	Site Site   `json:"site"`
	User User   `json:"user"`
	// Language is that of the UI of the person ("en", "de"): for the texts the plugin writes itself; those of the
	// manifest the UI translates by its Translations, as it does the texts of the answer they hold.
	Language string `json:"language"`
	// Params are those of the link that led here (Target.Params): the next part of a long list, a filter.
	Params map[string]string `json:"params,omitempty"`
	// Card: the dashboard asks for the card of the view, which holds little (a number, a few lines).
	Card bool `json:"card,omitempty"`
}

// ViewResult is a view, or its card.
type ViewResult struct {
	// Count is the number a card shows beside its title (0: none); Alert says that it asks for something to be done.
	Count int  `json:"count,omitempty"`
	Alert bool `json:"alert,omitempty"`
	// Blocks are what it shows, in their order. A card with no blocks and no count is left out.
	Blocks []Block `json:"blocks,omitempty"`
}

// The kinds of blocks.
const (
	BlockHeading = "heading" // Text, as a heading
	BlockText    = "text"    // Text, as a paragraph, its lines kept
	BlockNotice  = "notice"  // Text, in a box of its Tone
	BlockFigures = "figures" // Figures, side by side
	BlockList    = "list"    // Items
	BlockTable   = "table"   // Columns and Rows
	BlockLinks   = "links"   // Links, in a line: to the next part of a long list, say
	BlockButtons = "buttons" // Buttons, in a line
	BlockForm    = "form"    // the fields of Action, filled with Values, and a button that starts it (not on a card)
)

// The tones of a notice.
const (
	ToneInfo    = "info" // the default
	ToneSuccess = "success"
	ToneWarning = "warning"
	ToneError   = "error"
)

// Block is a part of a view, of one of the kinds above (Kind); the fields of the other kinds stay empty.
type Block struct {
	Kind    string   `json:"kind"`
	Text    string   `json:"text,omitempty"`
	Tone    string   `json:"tone,omitempty"`
	Figures []Figure `json:"figures,omitempty"`
	Items   []Item   `json:"items,omitempty"`
	Columns []string `json:"columns,omitempty"`
	Rows    []Row    `json:"rows,omitempty"`
	Links   []Link   `json:"links,omitempty"`
	Buttons []Button `json:"buttons,omitempty"`
	// Action and Values: the action of a form (one of ContextView or ContextSite) and what its fields hold at first.
	Action string            `json:"action,omitempty"`
	Values map[string]string `json:"values,omitempty"`
}

// Figure is a number with its label.
type Figure struct {
	Label  string `json:"label"`
	Value  string `json:"value"`            // as the plugin writes it ("1,204", "98 %")
	Detail string `json:"detail,omitempty"` // "12 more than yesterday"
}

// Item is a line of a list.
type Item struct {
	Text    string   `json:"text"`
	Detail  string   `json:"detail,omitempty"`
	Chip    string   `json:"chip,omitempty"` // a short word beside it: a state, a number
	Link    *Target  `json:"link,omitempty"` // where its text leads
	Buttons []Button `json:"buttons,omitempty"`
}

// Row is a row of a table: a cell for each column, and buttons in a last column of their own.
type Row struct {
	Cells   []Cell   `json:"cells"`
	Buttons []Button `json:"buttons,omitempty"`
}

// Cell is a cell of a table.
type Cell struct {
	Text string  `json:"text"`
	Link *Target `json:"link,omitempty"`
}

// Target is where a link leads: to URL, to View, or to Page.
type Target struct {
	URL string `json:"url,omitempty"` // an address with https or http, opened in a tab of its own
	// View is a view of the plugin, this one or another, asked for with Params (ViewRequest.Params).
	View   string            `json:"view,omitempty"`
	Params map[string]string `json:"params,omitempty"`
	Page   string            `json:"page,omitempty"` // the address of a page of the site ("/events/concert"), to edit
}

// Link is a link of a BlockLinks.
type Link struct {
	Text string `json:"text"`
	Target
}

// Button starts an action of the plugin (of ContextView or ContextSite) with Params as the values of its fields: the
// UI asks the question of the action first, and for its fields where a required one is left empty. Who may not start
// the action sees no button.
type Button struct {
	Text   string            `json:"text,omitempty"` // default: the label of the action
	Action string            `json:"action"`
	Params map[string]string `json:"params,omitempty"`
}
