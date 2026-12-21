package plugins

import (
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/plugin"
)

// openAPI is plugin/openapi.yaml, read as plain maps.
func openAPI(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile("../../plugin/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// object is the map at the keys, nil where there is none.
func object(v any, keys ...string) map[string]any {
	for _, key := range keys {
		m, _ := v.(map[string]any)
		v = m[key]
	}
	m, _ := v.(map[string]any)
	return m
}

// jsonNames are the names the fields of the type have in JSON, those of an embedded struct among them.
func jsonNames(typ reflect.Type) []string {
	var names []string
	for _, field := range reflect.VisibleFields(typ) {
		if !field.IsExported() {
			continue
		}
		if field.Anonymous && field.Tag.Get("json") == "" {
			continue // its fields come one by one
		}
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// properties are the names of the properties of the schema, with those of the schemas it is allOf.
func properties(schemas map[string]any, schema map[string]any) []string {
	names := slices.Collect(maps.Keys(object(schema, "properties")))
	parts, _ := schema["allOf"].([]any)
	for _, part := range parts {
		part, _ := part.(map[string]any)
		if ref, ok := part["$ref"].(string); ok {
			part = object(schemas, strings.TrimPrefix(ref, "#/components/schemas/"))
		}
		names = append(names, properties(schemas, part)...)
	}
	slices.Sort(names)
	return names
}

// plugin/openapi.yaml describes the protocol as the Go types of the package plugin have it: every type with the same
// properties, the same paths, the same kinds of events, contexts, roles and fields, and every reference leads to a
// schema. The test lives here, not beside the file, so that the module of the package needs nothing but the standard
// library.
func TestTheOpenAPIDescriptionIsTheProtocol(t *testing.T) {
	doc := openAPI(t)
	schemas := object(doc, "components", "schemas")
	for _, value := range []any{
		plugin.Manifest{},
		plugin.Subscription{},
		plugin.Action{},
		plugin.Function{},
		plugin.Route{},
		plugin.Channel{},
		plugin.Field{},
		plugin.Event{},
		plugin.ReleaseLive{},
		plugin.SiteChanges{},
		plugin.Site{},
		plugin.PageEvent{},
		plugin.FormEntry{},
		plugin.FormValue{},
		plugin.CommentEvent{},
		plugin.VisitorComment{},
		plugin.Page{},
		plugin.Note{},
		plugin.Proposal{},
		plugin.Availability{},
		plugin.SheetEntry{},
		plugin.EventReply{},
		plugin.ActionRequest{},
		plugin.User{},
		plugin.ActionResult{},
		plugin.FunctionRequest{},
		plugin.FunctionResult{},
		plugin.RouteRequest{},
		plugin.RouteResponse{},
		plugin.ErrorBody{},
		plugin.AIProvider{},
		plugin.AIRequest{},
		plugin.AIMessage{},
		plugin.AIPart{},
		plugin.AIImage{},
		plugin.AITool{},
		plugin.AICall{},
		plugin.AIResult{},
		plugin.AIResponse{},
		plugin.AIUsage{},
		plugin.AIChunk{},
		plugin.Check{},
		plugin.CheckRequest{},
		plugin.CheckResult{},
		plugin.Finding{},
		plugin.Schedule{},
		plugin.ScheduleEvent{},
		plugin.Store{},
		plugin.Collection{},
		plugin.Document{},
		plugin.Query{},
		plugin.Condition{},
		plugin.QueryResult{},
		plugin.View{},
		plugin.ViewRequest{},
		plugin.ViewResult{},
		plugin.Block{},
		plugin.Figure{},
		plugin.Item{},
		plugin.Row{},
		plugin.Cell{},
		plugin.Target{},
		plugin.Link{},
		plugin.Button{},
	} {
		typ := reflect.TypeOf(value)
		schema := object(schemas, typ.Name())
		if schema == nil {
			t.Errorf("no schema %s", typ.Name())
			continue
		}
		if want, got := jsonNames(typ), properties(schemas, schema); !slices.Equal(want, got) {
			t.Errorf("%s: the type has %v, the schema %v", typ.Name(), want, got)
		}
	}

	paths := slices.Sorted(maps.Keys(object(doc, "paths")))
	want := []string{plugin.PathActions + "{id}", plugin.PathEvents, plugin.PathFunctions + "{name}", plugin.PathHealth, plugin.PathManifest, plugin.PathRoutes, plugin.PathAIComplete, plugin.PathAIStream, plugin.PathChecks + "{name}", plugin.PathStore + "{collection}/{key}", plugin.PathQuery + "{collection}", plugin.PathViews + "{name}"}
	if slices.Sort(want); !slices.Equal(paths, want) {
		t.Errorf("paths: %v, the package %v", paths, want)
	}

	enums := []struct {
		schema map[string]any
		want   []string
	}{
		{object(schemas, "EventType"), []string{plugin.EventReleaseLive, plugin.EventPagePublished, plugin.EventPageChanged, plugin.EventPageWithdrawn, plugin.EventFormEntry, plugin.EventCommentPosted, plugin.EventCommentDecided, plugin.EventSchedule}},
		{object(schemas, "Condition", "properties", "op"), plugin.Ops},
		{object(schemas, "Action", "properties", "context"), []string{plugin.ContextSite, plugin.ContextPage, plugin.ContextView}},
		{object(schemas, "View", "properties", "role"), []string{plugin.RoleEditor, plugin.RolePublisher, plugin.RoleAdmin}},
		{object(schemas, "Block", "properties", "kind"), []string{plugin.BlockHeading, plugin.BlockText, plugin.BlockNotice, plugin.BlockFigures, plugin.BlockList, plugin.BlockTable, plugin.BlockLinks, plugin.BlockButtons, plugin.BlockForm}},
		{object(schemas, "Block", "properties", "tone"), []string{plugin.ToneInfo, plugin.ToneSuccess, plugin.ToneWarning, plugin.ToneError}},
		{object(schemas, "Action", "properties", "role"), []string{plugin.RoleEditor, plugin.RolePublisher, plugin.RoleAdmin}},
		{object(schemas, "Field", "properties", "type"), []string{plugin.FieldText, plugin.FieldTextarea, plugin.FieldBoolean, plugin.FieldSelect}},
		{object(schemas, "Note", "properties", "state"), plugin.NoteStates},
		{object(schemas, "SheetEntry", "properties", "kind"), []string{plugin.SheetText, plugin.SheetLong, plugin.SheetFile}},
		{object(schemas, "VisitorComment", "properties", "writer"), []string{plugin.WriterGuest, plugin.WriterAccount, plugin.WriterSite}},
		{object(schemas, "VisitorComment", "properties", "state"), []string{plugin.CommentWaiting, plugin.CommentShown, plugin.CommentRefused, plugin.CommentDeleted}},
		{object(schemas, "EventReply", "properties", "verdict"), []string{plugin.VerdictSpam, plugin.VerdictFits}},
		{object(schemas, "AIMessage", "properties", "role"), []string{plugin.AIRoleSystem, plugin.AIRoleUser, plugin.AIRoleAssistant, plugin.AIRoleTool}},
	}
	for _, enum := range enums {
		var got []string
		values, _ := enum.schema["enum"].([]any)
		for _, v := range values {
			got = append(got, v.(string))
		}
		if !slices.Equal(got, enum.want) {
			t.Errorf("enum %v, the package %v", got, enum.want)
		}
	}
	if api := object(schemas, "Manifest", "properties", "api")["const"]; api != plugin.APIVersion ||
		!strings.HasSuffix(plugin.APIVersion, "/"+object(doc, "info")["version"].(string)) {
		t.Errorf("the version: %v, info %v, the package %s", api, object(doc, "info")["version"], plugin.APIVersion)
	}

	var refs func(node any)
	refs = func(node any) {
		switch node := node.(type) {
		case map[string]any:
			if ref, ok := node["$ref"].(string); ok {
				section, name, _ := strings.Cut(strings.TrimPrefix(ref, "#/components/"), "/")
				if object(doc, "components", section, name) == nil {
					t.Errorf("%s leads nowhere", ref)
				}
			}
			for _, inner := range node {
				refs(inner)
			}
		case []any:
			for _, inner := range node {
				refs(inner)
			}
		}
	}
	refs(doc)
}
