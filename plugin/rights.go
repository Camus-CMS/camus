package plugin

import (
	"slices"
	"sort"
)

// The rights of a plugin (see "Rights" in docs/PLUGINS.md): Camus hands a plugin only what an administrator granted it,
// one right at a time. A plugin asks for them with its manifest (Manifest.Rights): the events it hears, the channel it
// is, the actions it offers, the views it shows, its functions and its routes, its checks, its schedules, its store and
// the hosts it reaches. What an updated manifest asks for beyond what was granted waits until an administrator grants
// it as well; meanwhile the plugin keeps what it has.
const (
	// RightRelease: it hears what went live (EventReleaseLive): the addresses that changed and the cache tags.
	RightRelease = "release"
	// RightPages: it hears of the pages everybody may see (EventPagePublished, EventPageChanged,
	// EventPageWithdrawn), as visitors see them, of the types its scope names (none: every type).
	RightPages = "pages"
	// RightForms: it takes the entries of the forms whose editors hand them to the plugins (EventFormEntry): what
	// visitors entered, personal data.
	RightForms = "forms"
	// RightComments: it hears of the comments of the visitors of the sites that use it (EventCommentPosted,
	// EventCommentDecided): what visitors wrote, under their names; and may refuse a new one as spam (VerdictSpam).
	RightComments = "comments"
	// RightChannel: it is a channel the editors send pages to (Manifest.Channel), and hears of those pages with the
	// values the editors set; its scope names what it does besides: ScopeFeed, ScopeAvailability.
	RightChannel = "channel"
	// RightActions: it offers actions in the editorial UI to the roles its scope names (RoleEditor, RolePublisher,
	// RoleAdmin), and hears who starts them.
	RightActions = "actions"
	// RightViews: it shows views in the editorial UI, and cards on the dashboard (Manifest.Views), to the roles its
	// scope names (RoleEditor, RolePublisher, RoleAdmin), and hears who opens them.
	RightViews = "views"
	// RightFunctions: the templates show what its functions answer, on the pages of the live servers.
	RightFunctions = "functions"
	// RightRoutes: it answers visitors at its routes, below the addresses of the sites.
	RightRoutes = "routes"
	// RightChecks: it checks the pages everybody may see before they go live, of the types its scope names (none:
	// every type), and holds a release with what it finds (Manifest.Checks).
	RightChecks = "checks"
	// RightSchedules: it hears of the times of its schedules (Manifest.Schedules, EventSchedule).
	RightSchedules = "schedules"
	// RightStore: Camus keeps the collections of its store (Manifest.Store), in the storage of the editorial server.
	RightStore = "store"
	// RightNetwork: it reaches the hosts its scope names (Manifest.Network) on the internet, through the proxy of
	// Camus, where the server runs the program in its sandbox.
	RightNetwork = "network"
)

// RightNames are the names of the rights, in the order the editorial UI shows them.
var RightNames = []string{
	RightRelease, RightPages, RightChecks, RightForms, RightComments, RightChannel, RightActions, RightViews,
	RightFunctions, RightRoutes, RightSchedules, RightStore, RightNetwork,
}

// What a channel does besides taking the pages the editors send it (the scope of RightChannel).
const (
	// ScopeFeed: the live servers serve the pages sent to it, for the target to fetch (Channel.Feed).
	ScopeFeed = "feed"
	// ScopeAvailability: the pages sent to it show how it stands with their tickets (Channel.Availability).
	ScopeAvailability = "availability"
)

// Right is a right a plugin asks for, or one it was granted.
type Right struct {
	Name string `json:"name"` // RightRelease, …
	// Scope narrows it, sorted: the types of the pages (RightPages, RightChecks; none: every type), the roles the
	// actions and the views are for (RightActions, RightViews), what a channel does besides (RightChannel: ScopeFeed,
	// ScopeAvailability), the hosts it reaches (RightNetwork; none: every host it asks for, as the configuration
	// grants it).
	Scope []string `json:"scope,omitempty"`
}

// Rights are the rights the manifest asks for, in the order of RightNames: those of the events it hears of (of a
// channel, the events of its pages come with RightChannel), of the channel, the actions, the views, the functions (but
// the one that tells the availability of a channel, which comes with ScopeAvailability), the routes, the checks (with
// the types of their pages), the schedules, the store and the network (with its hosts).
func (m *Manifest) Rights() []Right {
	asked := map[string]*Right{}
	ask := func(name string, scope ...string) {
		right := asked[name]
		if right == nil {
			right = &Right{Name: name}
			asked[name] = right
		}
		right.Scope = appendNew(right.Scope, scope...)
	}
	everyType := false
	for _, sub := range m.Events {
		switch {
		case sub.Type == EventReleaseLive:
			ask(RightRelease)
		case sub.Type == EventFormEntry:
			ask(RightForms)
		case IsCommentEvent(sub.Type):
			ask(RightComments)
		case IsPageEvent(sub.Type) && m.Channel == nil:
			ask(RightPages, sub.PageTypes...)
			everyType = everyType || len(sub.PageTypes) == 0
		}
	}
	if pages := asked[RightPages]; pages != nil && everyType {
		pages.Scope = nil
	}
	if m.Channel != nil {
		ask(RightChannel)
		if m.Channel.Feed {
			ask(RightChannel, ScopeFeed)
		}
		if m.Channel.Availability != "" {
			ask(RightChannel, ScopeAvailability)
		}
	}
	for _, action := range m.Actions {
		role := action.Role
		if role == "" {
			role = RolePublisher
		}
		ask(RightActions, role)
	}
	for _, view := range m.Views {
		role := view.Role
		if role == "" {
			role = RoleEditor
		}
		ask(RightViews, role)
	}
	for _, fn := range m.Functions {
		if m.Channel == nil || fn.Name != m.Channel.Availability {
			ask(RightFunctions)
		}
	}
	if len(m.Routes) > 0 {
		ask(RightRoutes)
	}
	everyChecked := false
	for _, check := range m.Checks {
		ask(RightChecks, check.PageTypes...)
		everyChecked = everyChecked || len(check.PageTypes) == 0
	}
	if checks := asked[RightChecks]; checks != nil && everyChecked {
		checks.Scope = nil
	}
	if len(m.Schedules) > 0 {
		ask(RightSchedules)
	}
	if m.Store != nil && len(m.Store.Collections) > 0 {
		ask(RightStore)
	}
	if len(m.Network) > 0 {
		ask(RightNetwork, m.Network...)
	}
	var rights []Right
	for _, name := range RightNames {
		if right := asked[name]; right != nil {
			sort.Strings(right.Scope)
			rights = append(rights, *right)
		}
	}
	return rights
}

// appendNew appends to list what it does not hold yet.
func appendNew(list []string, values ...string) []string {
	for _, value := range values {
		if !slices.Contains(list, value) {
			list = append(list, value)
		}
	}
	return list
}
