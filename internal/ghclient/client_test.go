package ghclient

import (
	"encoding/json"
	"testing"

	"github.com/bgar324/prd/internal/model"
)

// TestParseGHPayload verifies we decode a realistic `gh pr list --json` payload
// into the domain model, including CI rollup, change requests, and reviewers.
func TestParseGHPayload(t *testing.T) {
	raw := `[` +
		`{` +
		`"number": 28391,` +
		`"title": "Guardrail select not updating",` +
		`"url": "https://github.com/lindy-ai/lindy/pull/28391",` +
		`"author": {"login": "bgar324"},` +
		`"isDraft": false,` +
		`"state": "OPEN",` +
		`"baseRefName": "main",` +
		`"headRefName": "fix/guardrail",` +
		`"updatedAt": "2026-08-07T20:10:00Z",` +
		`"labels": [{"name": "bug"}, {"name": "ui"}],` +
		`"reviewDecision": "REVIEW_REQUIRED",` +
		`"mergeable": "MERGEABLE",` +
		`"mergeStateStatus": "BLOCKED",` +
		`"reviewRequests": [{"__typename":"User","login":"adrijere"},{"__typename":"Team","login":"eng"}],` +
		`"latestReviews": [{"state":"COMMENTED"},{"state":"CHANGES_REQUESTED"}],` +
		`"statusCheckRollup": [` +
		`{"__typename":"CheckRun","name":"lint","status":"COMPLETED","conclusion":"SUCCESS"},` +
		`{"__typename":"CheckRun","name":"tests","status":"COMPLETED","conclusion":"FAILURE"},` +
		`{"__typename":"CheckRun","name":"e2e","status":"IN_PROGRESS","conclusion":null}` +
		`]` +
		`}` +
		`]`

	var gh []ghPR
	if err := json.Unmarshal([]byte(raw), &gh); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(gh) != 1 {
		t.Fatalf("want 1 pr, got %d", len(gh))
	}
	p := gh[0].toDomain()

	if p.Number != 28391 || p.Title != "Guardrail select not updating" {
		t.Fatalf("identity mismatch: %+v", p)
	}
	if p.Author != "bgar324" {
		t.Fatalf("author: %q", p.Author)
	}
	if len(p.Labels) != 2 || p.Labels[0] != "bug" || p.Labels[1] != "ui" {
		t.Fatalf("labels: %v", p.Labels)
	}
	if len(p.Reviewers) != 2 || p.Reviewers[0] != "adrijere" {
		t.Fatalf("reviewers: %v", p.Reviewers)
	}
	if !p.HasChangesRequested {
		t.Fatal("expected HasChangesRequested=true from latestReviews")
	}
	if p.MergeState != "BLOCKED" || p.Mergeable != "MERGEABLE" {
		t.Fatalf("merge state: %q / %q", p.Mergeable, p.MergeState)
	}
	// 1 success, 1 failure, 1 running -> failing dominates.
	if p.CI.State != model.CIFailing {
		t.Fatalf("CI state: want failing, got %v", p.CI.State)
	}
	if p.CI.Failing != 1 || p.CI.Passing != 1 || p.CI.Running != 1 {
		t.Fatalf("CI counts: %+v", p.CI)
	}
}

func TestHostFromURL(t *testing.T) {
	cases := map[string]string{
		"https://github.com/owner/repo": "github.com",
		"https://gh.example.com/o/r":    "gh.example.com",
		"":                              "github.com",
	}
	for in, want := range cases {
		if got := hostFromURL(in); got != want {
			t.Errorf("hostFromURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRemoteRegexes(t *testing.T) {
	scp := "git@github.com:lindy-ai/lindy.git"
	m := scpLike.FindStringSubmatch(scp)
	if m == nil || m[1] != "github.com" || m[2] != "lindy-ai/lindy" {
		t.Fatalf("scp regex mismatch: %v", m)
	}
	h := "https://github.com/lindy-ai/lindy"
	m = httpsLike.FindStringSubmatch(h)
	if m == nil || m[1] != "github.com" || m[2] != "lindy-ai/lindy" {
		t.Fatalf("https regex mismatch: %v", m)
	}
}
