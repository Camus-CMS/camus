package publish

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/camus-cms/camus/internal/audit"
)

// Audited is the store with every change of what proves what was live told to rec before it is made (see package
// audit): a release written (audit.ActionReleaseCreate), made live (ActionReleaseActivate) or deleted
// (ActionReleaseDelete), and every event of the four-eyes approval (ActionApproval). A change rec cannot record is not
// made. The objects of the releases are named by their hashes there, and the releases being prepared are working state:
// neither is told of. Where rec is an ApprovalWitness, the log of the approvals counts only where it vouches for it.
func Audited(store Store, rec audit.Recorder) Store {
	return &auditedStore{Store: store, rec: rec}
}

type auditedStore struct {
	Store
	rec audit.Recorder
}

func (s *auditedStore) record(ctx context.Context, event audit.Event) error {
	if err := audit.Record(ctx, s.rec, event); err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	return nil
}

// PutRelease tells of the release, then writes it.
func (s *auditedStore) PutRelease(ctx context.Context, release *Release) error {
	details := map[string]any{"root": audit.SHA256(release.Root), "files": release.Files, "author": release.Author}
	for key, value := range map[string]string{
		"parent": release.Parent, "message": release.Message, "workspace": release.Workspace,
		"variants": audit.SHA256(release.Variants), "search": audit.SHA256(release.Search),
		"html": audit.SHA256(release.HTML),
	} {
		if value != "" {
			details[key] = value
		}
	}
	if len(release.Paths) > 0 {
		details["paths"] = release.Paths
	}
	event := audit.Event{
		Action: audit.ActionReleaseCreate, Target: map[string]string{"release": release.ID}, Details: details,
	}
	if err := s.record(ctx, event); err != nil {
		return err
	}
	return s.Store.PutRelease(ctx, release)
}

// Activate tells of the activation, then makes the release live. Details "at" is the time of the activation, which
// names it in the store as well.
func (s *auditedStore) Activate(ctx context.Context, activation Activation) error {
	details := map[string]any{"by": activation.By, "at": activation.At.UTC().Format(time.RFC3339Nano)}
	if activation.Reason != "" {
		details["reason"] = activation.Reason
	}
	if activation.Approval != "" {
		details["approval"] = activation.Approval
	}
	if len(activation.Approvers) > 0 {
		details["approvers"] = activation.Approvers
	}
	if activation.Emergency {
		details["emergency"] = true
	}
	if !activation.Scheduled.IsZero() {
		details["scheduled"] = activation.Scheduled.UTC().Format(time.RFC3339)
	}
	event := audit.Event{
		Action: audit.ActionReleaseActivate, Target: map[string]string{"release": activation.ReleaseID},
		Details: details,
	}
	if err := s.record(ctx, event); err != nil {
		return err
	}
	return s.Store.Activate(ctx, activation)
}

// Holder is an audit recorder that holds releases as evidence: the garbage collection deletes none it holds from the
// release store, whatever its options say (see GC), such as one whose period has not ended and that no other place
// keeps. The store of Audited asks its recorder, where that is one.
type Holder interface {
	// Holds reports whether the release must stay in the release store.
	Holds(ctx context.Context, release ReleaseInfo) (bool, error)
}

// Holds asks the recorder whether it holds the release; one that is no Holder holds none.
func (s *auditedStore) Holds(ctx context.Context, release ReleaseInfo) (bool, error) {
	if holder, ok := s.rec.(Holder); ok {
		return holder.Holds(ctx, release)
	}
	return false, nil
}

// DeleteRelease tells of the deletion, then deletes the release.
func (s *auditedStore) DeleteRelease(ctx context.Context, id string) error {
	event := audit.Event{Action: audit.ActionReleaseDelete, Target: map[string]string{"release": id}}
	if err := s.record(ctx, event); err != nil {
		return err
	}
	return s.Store.DeleteRelease(ctx, id)
}

// AppendApproval tells of the event of the approval, then appends it to its log; where that fails, the recorder hears
// of it once more, with audit.ResultFailed, so that it knows the log lacks it.
func (s *auditedStore) AppendApproval(ctx context.Context, approval ApprovalEvent) error {
	event := ApprovalAudit(approval)
	if err := s.record(ctx, event); err != nil {
		return err
	}
	if err := s.Store.AppendApproval(ctx, approval); err != nil {
		event.Result = audit.ResultFailed
		_ = s.record(ctx, event) // the recorder may fail as well: the witness then finds the log of the approvals short
		return err
	}
	return nil
}

// ApprovalWitness is an audit recorder that heard of every event of the four-eyes approval (see Audited): it vouches
// for the log of the approvals, by which the approval decides. The store of Audited asks it whenever the log is read,
// so that an event written into it past Camus, or taken from it, decides nothing.
type ApprovalWitness interface {
	// VouchApprovals returns an error that wraps ErrApprovalsChanged unless events, the log of the approvals as the
	// store has it, are those it heard of.
	VouchApprovals(ctx context.Context, events []ApprovalEvent) error
}

// Approvals reads the log of the approvals, which the recorder vouches for, where it is an ApprovalWitness.
func (s *auditedStore) Approvals(ctx context.Context) ([]ApprovalEvent, error) {
	events, err := s.Store.Approvals(ctx)
	if err != nil {
		return nil, err
	}
	if witness, ok := s.rec.(ApprovalWitness); ok {
		if err := witness.VouchApprovals(ctx, events); err != nil {
			return nil, err
		}
	}
	return events, nil
}

// ApprovalAudit is the event the audit hears of for an event of the approval (see Audited).
func ApprovalAudit(approval ApprovalEvent) audit.Event {
	target := map[string]string{"request": approval.Request}
	if approval.Release != "" {
		target["release"] = approval.Release
	}
	details := map[string]any{"by": approval.By}
	if approval.Note != "" {
		details["note"] = approval.Note
	}
	if !approval.LiveAt.IsZero() {
		details["live_at"] = approval.LiveAt.UTC().Format(time.RFC3339)
	}
	if len(approval.Authors) > 0 {
		details["authors"] = approval.Authors
	}
	if approval.External > 0 {
		details["external"] = approval.External
		details["external_paths"] = approval.ExternalPaths
	}
	if len(approval.As) > 0 {
		details["as"] = approval.As
	}
	if len(approval.To) > 0 {
		details["to"] = approval.To
	}
	return audit.Event{Action: audit.ActionApproval + approval.Action, Target: target, Details: details}
}

// PutBlobStream streams the blob where the store can (see BlobStreamer), else reads it whole.
func (s *auditedStore) PutBlobStream(ctx context.Context, content io.Reader) (string, error) {
	if streamer, ok := s.Store.(BlobStreamer); ok {
		return streamer.PutBlobStream(ctx, content)
	}
	data, err := io.ReadAll(content)
	if err != nil {
		return "", err
	}
	return s.Store.PutBlob(ctx, data)
}
