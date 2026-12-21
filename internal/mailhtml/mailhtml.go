// Package mailhtml makes the HTML of the e-mails Camus sends to the visitors of a site, beside their plain text (see
// package mail): FromText turns the text into HTML, its links on a line of their own into buttons, and Render puts that
// in the frame of the site, the template mail.gohtml of its theme or the built-in one, and writes the CSS of the frame
// into the style attribute of each element it applies to (Inline), since many mail programs (Outlook above all) ignore
// a style sheet. The text stays what the e-mail says: the HTML shows the same, in the look of the site.
package mailhtml

import (
	_ "embed" // the built-in frame
	"fmt"
	"html/template"
	"strings"
)

// View is what the template of an e-mail gets.
type View struct {
	Lang string // the language of the e-mail ("de")
	// Kind is what the e-mail is: invitation, registration, approval, notification, password, address, subscription
	// or announcement (as camus.mail.messages counts them).
	Kind    string
	Subject string
	// Preview is a line mail programs show beside the subject, before the e-mail is opened; "" for none.
	Preview string
	Site    Site
	// Settings are the settings of the theme for the site, in the language of the e-mail, as its pages get them.
	Settings map[string]any
	Body     template.HTML // the e-mail above the line "-- " (see FromText)
	Footer   template.HTML // below it: why the e-mail comes, how to end what it comes from
	Text     string        // the whole e-mail as plain text
	// Unsubscribe is the link that ends the subscription the e-mail comes from (the footer has it already); "" for
	// none.
	Unsubscribe string
}

// Site is the site an e-mail comes from.
type Site struct {
	Title string
	Link  string // its public address (base_url), "" when it has none
	// Assets is where the files of its theme are, with a slash at the end ("https://example.org/assets/"); "" without
	// Link.
	Assets string
}

// Frame is how a site puts its e-mails: the template of its theme and the settings of the site for it.
type Frame struct {
	Template *template.Template // templates/mail.gohtml of the theme; nil: the built-in frame
	Settings map[string]any
}

//go:embed builtin.gohtml
var builtinSource string

// builtin is the frame of a site whose theme has none: plain, with the accent color of the theme where it has one
// (the setting accent_color, as the built-in theme).
var builtin = template.Must(template.New("mail.gohtml").Parse(builtinSource))

// Render puts the e-mail in the frame and writes the CSS of the frame into the elements; the HTML document it returns
// is the body of the e-mail. A frame of a theme that fails is an error: then the built-in one is the one to take.
func Render(frame Frame, view View) (string, error) {
	tpl := builtin
	if frame.Template != nil {
		tpl = frame.Template
	}
	view.Settings = frame.Settings
	if view.Settings == nil {
		view.Settings = map[string]any{}
	}
	var out strings.Builder
	if err := tpl.Execute(&out, view); err != nil {
		return "", fmt.Errorf("the frame of the e-mail: %w", err)
	}
	inlined, err := Inline(out.String())
	if err != nil {
		return "", fmt.Errorf("the frame of the e-mail: %w", err)
	}
	return inlined, nil
}
