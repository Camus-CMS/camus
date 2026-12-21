package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/plugin"
)

// The kinds of a place (Profile.Kind).
const (
	KindForm    = "form"
	KindWebhook = "webhook"
	KindFeed    = "feed"
	KindAPI     = "api"
)

// Profile describes a place outside Camus as a channel: what it is, which pages it takes and what the editors set for
// each, and, by its kind, the form a person fills in there, the address that takes the pages, the requests of its
// interface (see API), or nothing more for a place that fetches them. Texts are in English or in the language of the
// place; Translations gives them in the languages of the editorial UI.
//
//	kind: form
//	title: Event tips of the radio
//	form: https://radio.example/event-tips
//	page_types: [event]
//	fields:
//	  - {name: category, label: Category, type: select, options: [Concert, Theater, Market],
//	     suggest: "What kind of event it is"}
//	sheet:
//	  - {label: Title, value: "{{.LD.name}}", max: 80, required: true}
//	  - {label: Date, value: '{{date "02.01.2006" .LD.startDate}}', required: true}
//	  - {label: Postal code, value: '{{get .LD "location.address.postalCode"}}', required: true}
//	  - {label: Category, value: "{{.Channel.category}}", choices: [Concert, Theater, Market]}
//	  - {label: Text, value: "{{plain .LD.description}}", kind: long, max: 1200}
//	  - {label: Tip, value: "{{plain .LD.description}}", kind: long, max: 400,
//	     write: "An inviting text of three or four sentences for the event tips of the radio"}
//	  - {label: Image, value: '{{get .LD "image.contentUrl"}}', kind: file}
type Profile struct {
	Kind string `yaml:"kind"`
	// ID is the ID of the manifest (default "channel"): the server names the plugin itself, in its configuration.
	ID          string `yaml:"id"`
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
	// PageTypes are the types of the pages it takes (default event).
	PageTypes []string `yaml:"page_types"`
	// Fields are what the editors set for each page, or for a folder (see plugin.Channel.Fields).
	Fields []Field `yaml:"fields"`
	// Settings are what a site sets once, in its dialog (Sites, Plugins): the same for every page, such as the person
	// a form names as the contact. The templates of a sheet read them as .Site.Settings.<name>.
	Settings []Field `yaml:"settings"`
	// Feed: the live servers serve what is sent to it as well (always for a feed).
	Feed bool `yaml:"feed"`
	// Translations: the texts of the profile in further languages, language → text → translation.
	Translations map[string]map[string]string `yaml:"translations"`

	// Form is the address of the form (a form).
	Form string `yaml:"form"`
	// Sheet are the fields of the form, in its order (a form).
	Sheet []SheetField `yaml:"sheet"`

	// URL is where the pages go (a webhook): https://, or http:// for a service beside the server.
	URL string `yaml:"url"`
	// SecretEnv names the variable of the environment with the secret that signs what is sent (X-Camus-Signature);
	// TokenEnv the one with a token sent as "Authorization: Bearer" (a webhook, an api; both may be empty).
	SecretEnv string `yaml:"secret_env"`
	TokenEnv  string `yaml:"token_env"`

	// API describes the interface of the place (an api).
	API *API `yaml:"api"`
}

// Field is a field the editors fill in for each page (see plugin.Field).
type Field struct {
	Name     string   `yaml:"name"`
	Label    string   `yaml:"label"`
	Help     string   `yaml:"help"`
	Type     string   `yaml:"type"`
	Options  []string `yaml:"options"`
	Required bool     `yaml:"required"`
	Default  string   `yaml:"default"`
	// Suggest tells the AI service what to suggest for a page (see plugin.Field.Suggest): a field of the channel
	// with it has a button in the editor of a page where the site uses the service for its channels.
	Suggest string `yaml:"suggest"`
}

// SheetField is a field of the form of a place, and how its value is made from the page.
type SheetField struct {
	// Label is the field as the form names it.
	Label string `yaml:"label"`
	// Value is a template of Go (text/template) that makes the value from the page (see sheetData and funcs).
	Value string `yaml:"value"`
	// Kind is how the editorial UI shows it: text (default), long (a text of several lines), file (an address of a
	// file to upload).
	Kind string `yaml:"kind"`
	// Help says how to enter it there.
	Help string `yaml:"help"`
	// Required: a page without a value cannot be entered (the note fails until the page has it).
	Required bool `yaml:"required"`
	// Max: the most characters the form takes. Camus shortens a longer value, with the AI service where the site uses
	// it for its channels (ai: [channels]), else at a word, with "…", and offers the shortened text to enter (see
	// plugin.SheetEntry.Max); the plugin tells a change of the page by the whole value.
	Max int `yaml:"max"`
	// Write tells the AI service what to write for the field from the value, where the form wants another text than
	// the page has: Camus has it written, within Max, where the site uses the service for its channels, and offers it
	// to enter (see plugin.SheetEntry.Write); the plugin tells a change of the page by the value.
	Write string `yaml:"write"`
	// Map turns a value into the words of the form (Konzert: Musik), Choices are the values the form offers: another
	// value is marked.
	Map     map[string]string `yaml:"map"`
	Choices []string          `yaml:"choices"`

	template *template.Template
}

// fieldName is the name of a field as the protocol takes it: small letters, digits and "_".
var fieldName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// LoadProfile reads and checks the profile in the file.
func LoadProfile(file string) (*Profile, error) {
	data, err := os.ReadFile(file) //nolint:gosec // G304: the file the operator names
	if err != nil {
		return nil, err
	}
	return ParseProfile(data)
}

// ParseProfile reads and checks a profile.
func ParseProfile(data []byte) (*Profile, error) {
	var profile Profile
	if err := yaml.UnmarshalWithOptions(data, &profile, yaml.Strict()); err != nil {
		return nil, fmt.Errorf("the profile: %w", err)
	}
	if err := profile.check(); err != nil {
		return nil, fmt.Errorf("the profile: %w", err)
	}
	return &profile, nil
}

// check checks the profile, fills in what it leaves to the defaults and parses the templates of its sheet.
func (p *Profile) check() error {
	if p.ID == "" {
		p.ID = "channel"
	}
	if len(p.PageTypes) == 0 {
		p.PageTypes = []string{"event"}
	}
	switch {
	case strings.TrimSpace(p.Title) == "":
		return errors.New("it has no title")
	case p.Kind != KindForm && p.Kind != KindWebhook && p.Kind != KindFeed && p.Kind != KindAPI:
		return fmt.Errorf("kind is form, webhook, api or feed, not %q", p.Kind)
	case p.API != nil && p.Kind != KindAPI:
		return errors.New("api describes the interface of a place of the kind api")
	}
	if err := checkFields("field", p.Fields); err != nil {
		return err
	}
	if err := checkFields("setting", p.Settings); err != nil {
		return err
	}
	switch p.Kind {
	case KindForm:
		return p.checkSheet()
	case KindWebhook:
		if !isWebAddress(p.URL, true) {
			return errors.New("url is where the pages go, https://… (or http://… for a service beside the server)")
		}
	case KindAPI:
		return p.checkAPI()
	}
	return nil
}

// checkFields checks fields (or settings, as what names them): each with a name of its own and a type the protocol
// knows.
func checkFields(what string, fields []Field) error {
	names := map[string]bool{}
	for _, field := range fields {
		if !fieldName.MatchString(field.Name) || names[field.Name] {
			return fmt.Errorf("the %s %q: no name (small letters, digits, _), or one of another", what, field.Name)
		}
		names[field.Name] = true
		switch field.Type {
		case "", plugin.FieldText, plugin.FieldTextarea, plugin.FieldBoolean:
		case plugin.FieldSelect:
			if len(field.Options) == 0 {
				return fmt.Errorf("the %s %q chooses among no options", what, field.Name)
			}
		default:
			return fmt.Errorf("the %s %q: the type %q is none the plugin knows", what, field.Name, field.Type)
		}
	}
	return nil
}

// checkSheet checks the form and its sheet, and parses the templates of the sheet.
func (p *Profile) checkSheet() error {
	if !isWebAddress(p.Form, false) {
		return errors.New("form is the address of the form, https://…")
	}
	if len(p.Sheet) == 0 {
		return errors.New("the sheet has no field")
	}
	if len(p.Sheet) > plugin.MaxSheet {
		return fmt.Errorf("the sheet has more than %d fields", plugin.MaxSheet)
	}
	for i := range p.Sheet {
		field := &p.Sheet[i]
		if strings.TrimSpace(field.Label) == "" {
			return fmt.Errorf("the field %d of the sheet has no label", i+1)
		}
		if field.Kind != "" && field.Kind != plugin.SheetText && field.Kind != plugin.SheetLong &&
			field.Kind != plugin.SheetFile {
			return fmt.Errorf("the field %q of the sheet: kind is text, long or file", field.Label)
		}
		parsed, err := template.New(field.Label).Funcs(funcs).Option("missingkey=zero").Parse(field.Value)
		if err != nil {
			return fmt.Errorf("the field %q of the sheet: %w", field.Label, err)
		}
		field.template = parsed
	}
	return nil
}

// isWebAddress says whether value is an address of the web with a host: https, or http where plain may be.
func isWebAddress(value string, plain bool) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" {
		return false
	}
	return parsed.Scheme == "https" || (plain && parsed.Scheme == "http")
}

// protocolFields are fields of the profile as the protocol has them.
func protocolFields(fields []Field) []plugin.Field {
	var out []plugin.Field
	for _, field := range fields {
		out = append(out, plugin.Field{
			Name: field.Name, Label: field.Label, Help: field.Help, Type: field.Type,
			Options: slices.Clone(field.Options), Required: field.Required, Default: field.Default,
			Suggest: field.Suggest,
		})
	}
	return out
}
