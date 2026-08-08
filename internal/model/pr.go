package model

import (
	"fmt"
	"strings"
	"time"
)

// PullRequest is the fully-decoded domain view of a GitHub PR. It carries only
// the fields the dashboard needs, decoupled from the gh CLI JSON shape.
type PullRequest struct {
	Number    int
	Title     string
	URL       string
	Author    string
	IsDraft   bool
	State     string // OPEN / CLOSED / MERGED
	Head      string // head branch
	Base      string // base branch
	UpdatedAt time.Time
	CreatedAt time.Time
	Labels    []string
	Reviewers []string // requested reviewer logins

	// Review state.
	ReviewDecision      string // APPROVED / REVIEW_REQUIRED / "" (unknown)
	HasChangesRequested bool   // a latest review requested changes

	// Merge state.
	Mergeable  string // MERGEABLE / CONFLICTING / UNKNOWN
	MergeState string // BEHIND / BLOCKED / CLEAN / DIRTY / UNSTABLE / HAS_HOOKS / UNKNOWN
	Behind     bool   // head is behind base (derived from MergeState)

	// CI summary, derived from the status check rollup.
	CI CISummary
}

// CISummary is an aggregate over a PR's check rollup.
type CISummary struct {
	Total   int
	Passing int
	Failing int
	Running int // in-progress or queued
	Pending int // waiting / pending / expected, not yet running
	Skipped int
	State   CIState
}

// CIState is the rolled-up lifecycle of a PR's checks.
type CIState int

const (
	CINone CIState = iota
	CIPassing
	CIFailing
	CIRunning
	CIPending
)

func (s CIState) Glyph() string {
	switch s {
	case CIPassing:
		return "✓"
	case CIFailing:
		return "✕"
	case CIRunning, CIPending:
		return "◷"
	default:
		return "—"
	}
}

func (s CIState) Label() string {
	switch s {
	case CIPassing:
		return "passing"
	case CIFailing:
		return "failing"
	case CIRunning:
		return "running"
	case CIPending:
		return "pending"
	default:
		return "no checks"
	}
}

// Check is a single status check (used by the detailed checks view).
type Check struct {
	Name      string
	State     string // raw gh state: SUCCESS / FAILURE / IN_PROGRESS / etc.
	Bucket    string // gh bucket: pass / fail / pending / skipping / cancelled
	Link      string
	StartedAt time.Time
}

func (c Check) Passed() bool  { return c.Bucket == "pass" }
func (c Check) Running() bool { return c.Bucket == "pending" }
func (c Check) Failed() bool  { return c.Bucket == "fail" || c.Bucket == "cancelled" }

// --- CI rollup from gh statusCheckRollup items ---

// RollupItem mirrors the subset of a statusCheckRollup entry we need. gh emits
// either a CheckRun or a StatusContext; we read the overlapping fields loosely.
type RollupItem struct {
	Typ        string  `json:"__typename"` // CheckRun | StatusContext
	Name       string  `json:"name"`
	Status     string  `json:"status"`     // CheckRun.status
	Conclusion *string `json:"conclusion"` // CheckRun.conclusion (nullable)
	State      string  `json:"state"`      // StatusContext.state
}

// SummarizeChecks reduces a raw rollup into a CISummary.
func SummarizeChecks(items []RollupItem) CISummary {
	s := CISummary{Total: len(items)}
	if len(items) == 0 {
		s.State = CINone
		return s
	}
	for _, it := range items {
		switch classify(it) {
		case CIPassing:
			s.Passing++
		case CIFailing:
			s.Failing++
		case CIRunning:
			s.Running++
		case CIPending:
			s.Pending++
		}
	}
	switch {
	case s.Failing > 0:
		s.State = CIFailing
	case s.Running > 0:
		s.State = CIRunning
	case s.Pending > 0:
		s.State = CIPending
	default:
		s.State = CIPassing
	}
	return s
}

// classify maps one rollup item to a CI bucket.
func classify(it RollupItem) CIState {
	if it.Typ == "StatusContext" || it.Conclusion == nil {
		// StatusContext uses State: SUCCESS/ERROR/FAILURE/PENDING/EXPECTED.
		switch strings.ToUpper(it.State) {
		case "SUCCESS":
			return CIPassing
		case "ERROR", "FAILURE":
			return CIFailing
		case "PENDING", "EXPECTED":
			return CIPending
		}
		// A CheckRun that has not completed yet (no conclusion): use Status.
		switch strings.ToUpper(it.Status) {
		case "IN_PROGRESS", "QUEUED":
			return CIRunning
		case "WAITING", "PENDING":
			return CIPending
		}
		return CIPending
	}
	// CheckRun completed: inspect Conclusion. A CANCELLED or STALE check is not a
	// real CI failure (matches `gh pr checks`, which buckets them separately), so
	// it must not flip a whole PR to CI FAIL. ACTION_REQUIRED still counts as a
	// failure because it blocks merge on required checks.
	switch strings.ToUpper(*it.Conclusion) {
	case "SUCCESS", "NEUTRAL", "SKIPPED", "CANCELLED", "STALE":
		return CIPassing
	case "FAILURE", "TIMED_OUT", "ACTION_REQUIRED":
		return CIFailing
	default:
		switch strings.ToUpper(it.Status) {
		case "IN_PROGRESS", "QUEUED":
			return CIRunning
		}
		return CIPassing
	}
}

// --- Derived GitHub status ---

// Badge is the single rolled-up GitHub status shown per PR.
type Badge int

const (
	BadgeGreen Badge = iota
	BadgeRunning
	BadgeCIFail
	BadgeReview
	BadgeChanges
	BadgeConflict
	BadgeBlocked
	BadgeDraft
	BadgePending
	BadgeUnknown
)

// Badge derives the dominant, most-actionable GitHub status for a PR.
// Priority keeps real blockers surfaced above transient/summary states.
func (p PullRequest) Badge() Badge {
	switch {
	case p.Mergeable == "CONFLICTING" || p.MergeState == "DIRTY":
		return BadgeConflict
	case p.CI.State == CIFailing:
		return BadgeCIFail
	case p.HasChangesRequested:
		return BadgeChanges
	case p.IsDraft:
		return BadgeDraft
	case p.CI.State == CIRunning:
		return BadgeRunning
	case p.CI.State == CIPending:
		return BadgePending
	case p.ReviewDecision == "REVIEW_REQUIRED":
		return BadgeReview
	case p.MergeState == "BLOCKED":
		return BadgeBlocked
	case p.approvedGreen():
		return BadgeGreen
	default:
		return BadgeUnknown
	}
}

// approvedGreen is "approved + mergeable + checks passing": the ready-to-merge state.
func (p PullRequest) approvedGreen() bool {
	if p.ReviewDecision != "APPROVED" {
		return false
	}
	if p.Mergeable != "MERGEABLE" {
		return false
	}
	return p.CI.State == CIPassing || p.CI.State == CINone
}

func (b Badge) Label() string {
	switch b {
	case BadgeGreen:
		return "GREEN"
	case BadgeRunning:
		return "RUNNING"
	case BadgeCIFail:
		return "CI FAIL"
	case BadgeReview:
		return "REVIEW"
	case BadgeChanges:
		return "CHANGES"
	case BadgeConflict:
		return "CONFLICT"
	case BadgeBlocked:
		return "BLOCKED"
	case BadgeDraft:
		return "DRAFT"
	case BadgePending:
		return "PENDING"
	default:
		return "—"
	}
}

// --- Columnar indicators for the dashboard row ---

// ReviewColumn is the per-PR review indicator ("✓ approved" / "◷ review" / …).
func (p PullRequest) ReviewColumn() (glyph, label string) {
	switch {
	case p.HasChangesRequested:
		return "✕", "changes"
	case p.ReviewDecision == "APPROVED":
		return "✓", "approved"
	case p.ReviewDecision == "REVIEW_REQUIRED":
		return "◷", "review"
	default:
		return "—", ""
	}
}

// MergeColumn is the per-PR mergeability indicator.
func (p PullRequest) MergeColumn() (glyph, label string) {
	if p.IsDraft {
		return "—", "draft"
	}
	switch p.Mergeable {
	case "MERGEABLE":
		return "✓", "mergeable"
	case "CONFLICTING":
		return "✕", "conflict"
	default:
		return "◷", "merge?"
	}
}

// CIColumn exposes the rolled-up check glyph + label.
func (p PullRequest) CIColumn() (glyph, label string) {
	return p.CI.State.Glyph(), p.CI.State.Label()
}

// ReviewersString joins requested reviewers for the detail view.
func (p PullRequest) ReviewersString() string {
	if len(p.Reviewers) == 0 {
		return "—"
	}
	return strings.Join(p.Reviewers, ", ")
}

// ID is the stable identity used to preserve selection across refreshes.
func (p PullRequest) ID() string { return fmt.Sprintf("%d", p.Number) }
