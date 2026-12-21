package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/catalog"
	"github.com/camus-cms/camus/internal/theme"
)

// The versions the catalogs switched off (see catalog.SwitchedOff): when the editorial server looks at the catalogs,
// it takes every switch-off of a theme or an extension they sign into the list beside the releases, which the audit
// records, and drops what a catalog it could read no longer switches off. A language pack holds no code: its switch-off
// marks it as a withdrawal does. An administrator may switch a version on all the same, with a reason, and off again.

// keepSwitchOffs brings the list of the versions switched off in line with the view of the catalogs, writes it where
// it changed, and records what changed in the audit. A source that could not be read lifts nothing.
func (a *API) keepSwitchOffs(ctx context.Context, view *catalogView) {
	watch := a.SwitchOffs
	if watch == nil || watch.Store == nil {
		return
	}
	a.switchOffMu.Lock()
	defer a.switchOffMu.Unlock()
	kept, _, err := catalog.ReadSwitchOffs(ctx, watch.Store)
	if err != nil {
		a.Log.ErrorContext(ctx, "the versions switched off cannot be read; the list read before holds", "err", err)
		return
	}
	readable := map[string]bool{} // the sources read now, by address
	next := catalog.SwitchOffs{}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, source := range view.Sources {
		if source.Error == "" {
			readable[source.Address] = true
		}
		for _, pkg := range source.Packages {
			if pkg.Kind == theme.KindLanguage {
				continue
			}
			for _, withdrawal := range pkg.Withdrawn {
				if !withdrawal.SwitchOff {
					continue
				}
				entry := catalog.SwitchedOff{
					Kind: pkg.Kind, Name: pkg.Name, Version: withdrawal.Version, Catalog: source.Catalog,
					Source: source.Address, Reason: withdrawal.Reason, Withdrawn: withdrawal.Time, Since: now,
				}
				if before := kept.Find(entry.Kind, entry.Name, entry.Version, entry.Catalog); before != nil {
					entry.Since, entry.On = before.Since, before.On
				}
				if next.Find(entry.Kind, entry.Name, entry.Version, entry.Catalog) == nil {
					next = append(next, entry)
				}
			}
		}
	}
	// What a source that could not be read, or that is no longer configured, switched off stays off.
	for _, before := range kept {
		if !readable[before.Source] && next.Find(before.Kind, before.Name, before.Version, before.Catalog) == nil {
			next = append(next, before)
		}
	}
	defer a.markSwitchOffs(view)
	if reflect.DeepEqual(byKey(kept), byKey(next)) {
		return
	}
	a.recordSwitchOffs(ctx, kept, next)
	if err := catalog.WriteSwitchOffs(ctx, watch.Store, next); err != nil {
		a.Log.ErrorContext(ctx, "the versions switched off cannot be written", "err", err)
		return
	}
	watch.Set(next)
}

// markSwitchOffs marks in the view the packages installed whose version is switched off now, which the view was made
// before.
func (a *API) markSwitchOffs(view *catalogView) {
	for i := range view.Sources {
		for j := range view.Sources[i].Packages {
			pkg := &view.Sources[i].Packages[j]
			if installed := pkg.Installed; installed != nil && installed.provenance != nil &&
				installed.provenance.Catalog == view.Sources[i].Catalog {
				installed.SwitchedOff = a.switchedOffFor(pkg.Kind, pkg.Name, installed.provenance)
			}
		}
	}
}

// byKey is the list by the keys of its entries, to compare two lists.
func byKey(list catalog.SwitchOffs) map[string]catalog.SwitchedOff {
	out := make(map[string]catalog.SwitchedOff, len(list))
	for _, entry := range list {
		out[entry.Key()] = entry
	}
	return out
}

// recordSwitchOffs records in the audit and the log what the catalogs switched off and what they no longer do, between
// the lists. A version installed here is a warning in the log.
func (a *API) recordSwitchOffs(ctx context.Context, before, after catalog.SwitchOffs) {
	ctx = audit.WithActor(ctx, audit.Server())
	for _, entry := range after {
		if before.Find(entry.Kind, entry.Name, entry.Version, entry.Catalog) != nil {
			continue
		}
		installed := a.installedHere(ctx, &entry)
		if installed {
			a.Log.WarnContext(ctx, "a catalog switched off a version installed here", "kind", entry.Kind,
				"name", entry.Name, "version", entry.Version, "catalog", entry.Catalog, "reason", entry.Reason)
		}
		a.recordSwitch(ctx, audit.ActionPackageSwitchOff, &entry, map[string]any{
			"catalog": entry.Catalog, "source": entry.Source, "version": entry.Version, "reason": entry.Reason,
			"withdrawn": entry.Withdrawn, "installed": installed,
		})
	}
	for _, entry := range before {
		if after.Find(entry.Kind, entry.Name, entry.Version, entry.Catalog) != nil {
			continue
		}
		a.Log.InfoContext(ctx, "a catalog no longer switches a version off", "kind", entry.Kind, "name", entry.Name,
			"version", entry.Version, "catalog", entry.Catalog)
		a.recordSwitch(ctx, audit.ActionPackageSwitchOn, &entry, map[string]any{
			"catalog": entry.Catalog, "version": entry.Version, "lifted": true,
		})
	}
}

// installedHere says whether the working tree has the version of the entry, installed from its catalog.
func (a *API) installedHere(ctx context.Context, entry *catalog.SwitchedOff) bool {
	installed, err := a.installed(ctx, entry.Kind, entry.Name)
	if err != nil || installed == nil || installed.provenance == nil {
		return false
	}
	return installed.provenance.Version == entry.Version && installed.provenance.Catalog == entry.Catalog
}

// recordSwitch records the switch of a version in the audit, as the server or a request did it.
func (a *API) recordSwitch(ctx context.Context, action string, entry *catalog.SwitchedOff, details map[string]any) {
	event := audit.Event{
		Action: action, Target: map[string]string{"kind": string(entry.Kind), "name": entry.Name}, Details: details,
	}
	if err := audit.Record(ctx, a.Audit, event); err != nil {
		a.Log.ErrorContext(ctx, "the audit of a version switched", "name", entry.Name, "err", err)
	}
}

// switchedOffFor is the entry of the version of the package installed here, from its catalog; nil where its catalog
// did not switch it off.
func (a *API) switchedOffFor(kind theme.Kind, name string, provenance *catalog.Provenance) *catalog.SwitchedOff {
	if a.SwitchOffs == nil || provenance == nil {
		return nil
	}
	return a.SwitchOffs.List().Find(kind, name, provenance.Version, provenance.Catalog)
}

// switchRequest is the body of PUT /catalog/switched-off.
type switchRequest struct {
	Kind    theme.Kind `json:"kind"`
	Name    string     `json:"name"`
	Version string     `json:"version"`
	Catalog string     `json:"catalog"`
	// On switches the version on all the same, against its catalog; false switches it off again.
	On bool `json:"on"`
	// Reason is why it is used all the same; required with On.
	Reason string `json:"reason"`
}

// maxSwitchReason is the longest reason to switch a version on again, in bytes.
const maxSwitchReason = 1000

// switchPackage: PUT /catalog/switched-off {"kind", "name", "version", "catalog", "on", "reason"} switches a version
// its catalog switched off on again, against the catalog, with the reason, or off again; 404 where its catalog did
// not switch it off.
func (a *API) switchPackage(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	watch := a.SwitchOffs
	if watch == nil || watch.Store == nil {
		writeErr(w, http.StatusNotFound, errors.New("no catalog switches versions off here"))
		return
	}
	var req switchRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("the body: %w", err))
		return
	}
	req.Reason = strings.TrimSpace(req.Reason)
	switch {
	case req.On && req.Reason == "":
		writeErr(w, http.StatusBadRequest, errors.New("switching a version on against its catalog needs a reason"))
		return
	case len(req.Reason) > maxSwitchReason:
		writeErr(w, http.StatusBadRequest, fmt.Errorf("the reason is longer than %d bytes", maxSwitchReason))
		return
	}
	a.switchOffMu.Lock()
	defer a.switchOffMu.Unlock()
	list, _, err := catalog.ReadSwitchOffs(r.Context(), watch.Store)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	entry := list.Find(req.Kind, req.Name, req.Version, req.Catalog)
	if entry == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("the catalog %s did not switch off the %s %s %s", req.Catalog,
			req.Kind, req.Name, req.Version))
		return
	}
	action := audit.ActionPackageSwitchOff
	details := map[string]any{"catalog": entry.Catalog, "version": entry.Version, "again": true}
	entry.On = nil
	if req.On {
		entry.On = &catalog.SwitchedOn{By: who.User, At: time.Now().UTC().Format(time.RFC3339), Reason: req.Reason}
		action = audit.ActionPackageSwitchOn
		details = map[string]any{"catalog": entry.Catalog, "version": entry.Version, "reason": req.Reason}
	}
	if err := audit.Record(r.Context(), a.Audit, audit.Event{
		Action: action, Target: map[string]string{"kind": string(entry.Kind), "name": entry.Name}, Details: details,
	}); err != nil {
		a.fail(w, r, fmt.Errorf("audit: %w", err))
		return
	}
	if err := catalog.WriteSwitchOffs(r.Context(), watch.Store, list); err != nil {
		a.fail(w, r, err)
		return
	}
	watch.Set(list)
	a.Log.WarnContext(r.Context(), "a version its catalog switched off was switched", "kind", entry.Kind,
		"name", entry.Name, "version", entry.Version, "catalog", entry.Catalog, "on", req.On, "user", who.User)
	writeJSON(w, http.StatusOK, entry)
}
