// Command camus-channel is a plugin of Camus (see package github.com/camus-cms/camus/plugin) that makes a place
// outside Camus a channel the editors send pages to (see plugin.Channel): a calendar of events of the region, a ticket
// seller, a portal. A profile in YAML describes the place; the server runs the program once for each place, each with
// a profile of its own. It knows four kinds of places:
//
//   - form: a place that takes events through a form on its website alone. The plugin cannot fill in a form of
//     another site, so it makes what a person enters there: a sheet with every field of the form, in its order, each
//     value as the form wants it (the date in its format, the text no longer than it takes, the category in its
//     words), to copy one by one (see plugin.Note.Sheet). The person says Entered once it is there; when the page
//     changes later, so that what is there is no longer right, the sheet says what changed and asks again. A page that
//     is withdrawn asks to take it out there.
//   - webhook: a place with an address that takes what is sent to it: each page that is sent, changed or withdrawn
//     goes there as JSON, signed with a secret.
//   - api: a place with a REST interface of its own, a ticket shop say: the profile describes the requests that put a
//     page there, change it and take it out, and how to read the answers: where the page is there, values proposed
//     for fields of the page (the address of its shop), and how it stands with the tickets, which the live servers
//     that run the plugin (live: true) show on the page (see plugin.Channel.Availability).
//   - feed: a place that fetches what is sent to it: the live servers that run the plugin (live: true) serve it at
//     /-/channels/<name>.ics and .jsonld (see plugin.Channel.Feed). A form, a webhook or an api can have a feed
//     as well.
//
// The environment of the plugin:
//
//	CHANNEL_PROFILE   the file of the profile (required)
//
// and the variables the profile names for its secrets (secret_env, token_env), which the configuration of the server
// passes on (pass_env). The profile (see Profile) and examples of it are in docs/PLUGINS.md, "camus-channel".
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/camus-cms/camus/plugin"
)

// version is the version of the plugin.
const version = "1.0.0"

func main() {
	file := strings.TrimSpace(os.Getenv("CHANNEL_PROFILE"))
	if file == "" {
		fmt.Fprintln(os.Stderr, "camus-channel: CHANNEL_PROFILE is not set")
		os.Exit(2)
	}
	profile, err := LoadProfile(file)
	if err != nil {
		fmt.Fprintln(os.Stderr, "camus-channel:", err)
		os.Exit(2)
	}
	served, err := newPlugin(profile, os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "camus-channel:", err)
		os.Exit(2)
	}
	plugin.Serve(served)
}

// The texts the plugin answers with (translated by the manifest).
const (
	noteEnter    = "Enter it in the form"
	noteEntered  = "Entered in the form"
	noteChanged  = "Changed since it was entered: enter the changes"
	noteMissing  = "Something the form needs is missing"
	noteGone     = "No longer sent or gone from the website: take it out there"
	noteSent     = "Sent"
	noteInFeed   = "In the feed"
	msgEntered   = "Noted as entered."
	msgNotLive   = "The page is not live: enter it once it is."
	msgNoSheet   = "There is nothing to enter for the page yet: it is sent once it is live."
	msgTakenOut  = "Noted: it is no longer there."
	descEntered  = "Says that what the sheet holds is entered in the form."
	descTakenOut = "Says that the page is taken out there."
	labelEntered = "Mark as entered"
	labelTaken   = "Mark as taken out"
	probMissing  = "Missing"
	probNotFound = "Not among the choices of the form"
	probBroken   = "Could not be made: the profile asks for something the page does not have"
)

// builtinTranslations are the texts of the plugin in German; a profile adds its own.
var builtinTranslations = map[string]map[string]string{"de": {
	noteEnter:    "Im Formular eintragen",
	noteEntered:  "Im Formular eingetragen",
	noteChanged:  "Seit dem Eintragen geändert: Änderungen eintragen",
	noteMissing:  "Etwas, das das Formular braucht, fehlt",
	noteGone:     "Nicht mehr gesendet oder von der Website verschwunden: dort herausnehmen",
	noteSent:     "Gesendet",
	noteInFeed:   "Im Feed",
	msgEntered:   "Als eingetragen notiert.",
	msgNotLive:   "Die Seite ist nicht live: Trag sie ein, sobald sie es ist.",
	msgNoSheet:   "Für die Seite gibt es noch nichts einzutragen: Sie wird gesendet, sobald sie live ist.",
	msgTakenOut:  "Notiert: Sie ist dort nicht mehr.",
	descEntered:  "Sagt, dass eingetragen ist, was das Blatt enthält.",
	descTakenOut: "Sagt, dass die Seite dort herausgenommen ist.",
	labelEntered: "Als eingetragen markieren",
	labelTaken:   "Als herausgenommen markieren",
	probMissing:  "Fehlt",
	probNotFound: "Keine Auswahl, die das Formular anbietet",
	probBroken:   "Ließ sich nicht bilden: Das Profil fragt nach etwas, das die Seite nicht hat",
}}

// The actions of a form, for a page: the editor offers each where the note of the page names it (see form.noteOf).
const (
	actionEntered  = "entered"
	actionTakenOut = "taken-out"
)

// newManifest is what the plugin tells Camus of itself: a channel for the pages of the types of the profile, with its
// fields, and for a form the actions that say a page was entered or taken out there.
func newManifest(profile *Profile) plugin.Manifest {
	var events []plugin.Subscription
	for _, eventType := range []string{plugin.EventPagePublished, plugin.EventPageChanged, plugin.EventPageWithdrawn} {
		events = append(events, plugin.Subscription{Type: eventType, PageTypes: profile.PageTypes})
	}
	translations := map[string]map[string]string{}
	for lang, texts := range builtinTranslations {
		translations[lang] = map[string]string{}
		for english, translated := range texts {
			translations[lang][english] = translated
		}
	}
	for lang, texts := range profile.Translations {
		if translations[lang] == nil {
			translations[lang] = map[string]string{}
		}
		for english, translated := range texts {
			translations[lang][english] = translated
		}
	}
	manifest := plugin.Manifest{
		API: plugin.APIVersion, ID: profile.ID, Version: version, Title: profile.Title,
		Description: profile.Description, Events: events, Settings: protocolFields(profile.Settings),
		Channel: &plugin.Channel{
			PageTypes: profile.PageTypes, Fields: protocolFields(profile.Fields),
			Feed: profile.Feed || profile.Kind == KindFeed,
		},
		Translations: translations,
	}
	if profile.API != nil && profile.API.Availability != nil {
		manifest.Functions = []plugin.Function{{
			Name:        functionAvailability,
			Description: "How it stands with the tickets of a page sent to the channel",
			MaxAge:      cmp.Or(profile.API.Availability.MaxAge, 60),
		}}
		manifest.Channel.Availability = functionAvailability
	}
	switch {
	case profile.Kind == KindWebhook:
		manifest.Network = []string{plugin.HostOf(profile.URL)} // where it sends the pages
	case profile.Kind == KindAPI && profile.API != nil:
		manifest.Network = []string{plugin.HostOf(profile.API.Base)} // the interface of the place
	}
	if profile.Kind == KindForm {
		manifest.Actions = []plugin.Action{
			{
				ID: actionEntered, Context: plugin.ContextPage, PageTypes: profile.PageTypes, Role: plugin.RoleEditor,
				Label: labelEntered, Description: descEntered, ByNote: true,
			},
			{
				ID: actionTakenOut, Context: plugin.ContextPage, PageTypes: profile.PageTypes, Role: plugin.RoleEditor,
				Label: labelTaken, Description: descTakenOut, ByNote: true,
			},
		}
	}
	return manifest
}

// newPlugin is the plugin of the profile; env reads the environment (the secrets of a webhook).
func newPlugin(profile *Profile, env func(string) string) (*plugin.Plugin, error) {
	served := &plugin.Plugin{Manifest: newManifest(profile)}
	switch profile.Kind {
	case KindForm:
		form := &form{profile: profile}
		served.OnPage = form.onPage
		served.Actions = map[string]func(context.Context, plugin.ActionRequest) (plugin.ActionResult, error){
			actionEntered:  form.entered,
			actionTakenOut: form.takenOut,
		}
	case KindWebhook:
		hook, err := newWebhook(profile, env)
		if err != nil {
			return nil, err
		}
		served.OnPage = hook.onPage
	case KindAPI:
		channel, err := newAPIChannel(profile, env)
		if err != nil {
			return nil, err
		}
		served.OnPage = channel.onPage
		if profile.API.Availability != nil {
			served.Functions = map[string]func(context.Context, plugin.FunctionRequest) (plugin.FunctionResult, error){
				functionAvailability: channel.availability,
			}
		}
	case KindFeed:
		served.OnPage = inFeed
	default:
		return nil, fmt.Errorf("the profile is of no kind the plugin knows: %q", profile.Kind)
	}
	return served, nil
}

// inFeed notes a page of a feed: there while it is sent, forgotten once it is not.
func inFeed(_ context.Context, event plugin.Event, _ plugin.PageEvent) (plugin.EventReply, error) {
	if event.Type == plugin.EventPageWithdrawn {
		return plugin.EventReply{Forget: true}, nil
	}
	return plugin.EventReply{Note: &plugin.Note{State: plugin.StateDone, Text: noteInFeed}}, nil
}

// errNoPage is an action of a page that came without one.
var errNoPage = plugin.Permanent(errors.New("the action is one of a page"))
