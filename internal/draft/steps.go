package draft

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/workspace"
)

// Steps is the history of a user's draft of a page, so that its changes can be undone one by one and done again: the
// texts the page had (as the draft had it, or the page itself before the draft began) before each change, and those
// that the undone changes made. Every change of the draft is a step: the text typed until a pause, a moved element, a
// chosen image, a change in the form. The steps lie beside the draft in a file of their own, which outlives the draft
// when a change brings it back to the page (an undo can, and a redo then begins the draft again); saving the draft or
// throwing it away ends them.
type Steps struct {
	User      string   `json:"user"`
	Path      string   `json:"path"`
	Workspace string   `json:"workspace,omitempty"`
	Undo      []string `json:"undo,omitempty"` // the texts before the changes, the last change last
	Redo      []string `json:"redo,omitempty"` // the texts the undone changes made, the one undone last last
}

// How much of the history is kept: the last 100 changes, and of those no more than 4 MB of text in all (the oldest
// go first).
const (
	maxSteps     = 100
	maxStepBytes = 4 << 20
)

// stepsFile names the file of the steps of a draft: that of the draft, ending in .steps instead of .json, so that a
// list of the drafts leaves it out.
func stepsFile(user, space, resourcePath string) string {
	return strings.TrimSuffix(file(user, space, resourcePath), ".json") + ".steps"
}

// StepsOf returns the steps of the user's draft of a page in the working tree or the workspace the request works in;
// none (empty steps) where there are none.
func (s *Store) StepsOf(ctx context.Context, user, resourcePath string) (*Steps, error) {
	space := workspace.NameFrom(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readSteps(ctx, user, space, resourcePath)
}

// Record adds a change of the user's draft of a page to its steps: before is the text the page had before it. A new
// change cannot be done again after an undo: the steps undone go.
func (s *Store) Record(ctx context.Context, user, resourcePath, before string) error {
	space := workspace.NameFrom(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	steps, err := s.readSteps(ctx, user, space, resourcePath)
	if err != nil {
		return err
	}
	steps.Undo, steps.Redo = append(steps.Undo, before), nil
	return s.writeSteps(ctx, steps)
}

// PutSteps stores the steps of a draft as they are (after an undo or a redo).
func (s *Store) PutSteps(ctx context.Context, steps *Steps) error {
	steps.Workspace = workspace.NameFrom(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeSteps(ctx, steps)
}

// DropSteps ends the steps of the user's draft of a page: it was saved or thrown away.
func (s *Store) DropSteps(ctx context.Context, user, resourcePath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dropSteps(ctx, stepsFile(user, workspace.NameFrom(ctx), resourcePath))
}

// readSteps: the steps of a draft, empty ones where there are none. The caller holds mu.
func (s *Store) readSteps(ctx context.Context, user, space, resourcePath string) (*Steps, error) {
	empty := &Steps{User: user, Path: resourcePath, Workspace: space}
	loaded, err := s.rw.Get(ctx, stepsFile(user, space, resourcePath))
	if errors.Is(err, resource.ErrNotFound) {
		return empty, nil
	}
	if err != nil {
		return nil, err
	}
	var steps Steps
	if json.Unmarshal(loaded.Data, &steps) != nil || steps.User != user || steps.Path != resourcePath ||
		steps.Workspace != space {
		return empty, nil
	}
	return &steps, nil
}

// writeSteps stores the steps of a draft, the oldest left out beyond the limits; steps with nothing to undo or redo
// are no file. The caller holds mu.
func (s *Store) writeSteps(ctx context.Context, steps *Steps) error {
	if len(steps.Undo) > maxSteps {
		steps.Undo = steps.Undo[len(steps.Undo)-maxSteps:]
	}
	if len(steps.Redo) > maxSteps {
		steps.Redo = steps.Redo[len(steps.Redo)-maxSteps:]
	}
	for size(steps.Undo)+size(steps.Redo) > maxStepBytes && len(steps.Undo)+len(steps.Redo) > 1 {
		if len(steps.Undo) > 0 { // the oldest change goes first, then the change undone first
			steps.Undo = steps.Undo[1:]
		} else {
			steps.Redo = steps.Redo[1:]
		}
	}
	name := stepsFile(steps.User, steps.Workspace, steps.Path)
	if len(steps.Undo) == 0 && len(steps.Redo) == 0 {
		return s.dropSteps(ctx, name)
	}
	b, err := json.Marshal(steps)
	if err != nil {
		return err
	}
	return s.rw.Put(ctx, name, b)
}

func (s *Store) dropSteps(ctx context.Context, name string) error {
	if err := s.rw.Delete(ctx, name); err != nil && !errors.Is(err, resource.ErrNotFound) {
		return err
	}
	return nil
}

func size(texts []string) int {
	total := 0
	for _, text := range texts {
		total += len(text)
	}
	return total
}
