package model

import (
	"testing"
	"time"
)

// ptr is a tiny helper to take the address of a string literal (for RollupItem
// conclusion, which is nullable in the gh payload).
func ptr(s string) *string { return &s }

func mkPR(num int, opts ...func(*PullRequest)) PullRequest {
	p := PullRequest{Number: num, Title: "t", State: "OPEN"}
	for _, o := range opts {
		o(&p)
	}
	return p
}

func draft(p *PullRequest)     { p.IsDraft = true }
func approved(p *PullRequest)  { p.ReviewDecision = "APPROVED" }
func reviewReq(p *PullRequest) { p.ReviewDecision = "REVIEW_REQUIRED" }
func changes(p *PullRequest)   { p.HasChangesRequested = true }
func conflict(p *PullRequest)  { p.Mergeable = "CONFLICTING" }
func mergeable(p *PullRequest) { p.Mergeable = "MERGEABLE" }
func blocked(p *PullRequest)   { p.MergeState = "BLOCKED" }
func clean(p *PullRequest)     { p.MergeState = "CLEAN" }
func behind(p *PullRequest)    { p.Behind = true }
func ciPass(p *PullRequest)    { p.CI = CISummary{State: CIPassing, Total: 3, Passing: 3} }
func ciFail(p *PullRequest)    { p.CI = CISummary{State: CIFailing, Total: 3, Failing: 1} }
func ciRun(p *PullRequest)     { p.CI = CISummary{State: CIRunning, Total: 3, Running: 1} }
func ciNone(p *PullRequest)    { p.CI = CISummary{State: CINone} }
func updatedAt(t time.Time) func(*PullRequest) {
	return func(p *PullRequest) { p.UpdatedAt = t }
}

func TestBadgeDerivation(t *testing.T) {
	cases := []struct {
		name string
		p    PullRequest
		want Badge
	}{
		{"conflict beats all", mkPR(1, ciFail, approved, mergeable, conflict), BadgeConflict},
		{"ci fail", mkPR(2, ciFail, approved, mergeable), BadgeCIFail},
		{"changes requested", mkPR(3, ciPass, changes, mergeable), BadgeChanges},
		{"draft masks review", mkPR(4, draft, reviewReq, ciPass), BadgeDraft},
		{"running ci", mkPR(5, ciRun, approved, mergeable), BadgeRunning},
		{"review required", mkPR(6, ciPass, reviewReq, mergeable), BadgeReview},
		{"approved green", mkPR(7, ciPass, approved, mergeable, clean), BadgeGreen},
		{"approved but blocked", mkPR(8, ciPass, approved, mergeable, blocked), BadgeBlocked},
		{"green with no checks", mkPR(9, ciNone, approved, mergeable), BadgeGreen},
		{"draft with failing ci surfaces ci fail", mkPR(10, draft, ciFail), BadgeCIFail},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.p.Badge(); got != c.want {
				t.Fatalf("Badge() = %v, want %v", got, c.want)
			}
		})
	}
}

func TestSummarizeChecks(t *testing.T) {
	t.Run("empty is none", func(t *testing.T) {
		s := SummarizeChecks(nil)
		if s.State != CINone {
			t.Fatalf("want CINone, got %v", s.State)
		}
	})
	t.Run("failure dominates", func(t *testing.T) {
		s := SummarizeChecks([]RollupItem{
			{Typ: "CheckRun", Status: "COMPLETED", Conclusion: ptr("SUCCESS")},
			{Typ: "CheckRun", Status: "COMPLETED", Conclusion: ptr("FAILURE")},
			{Typ: "CheckRun", Status: "IN_PROGRESS", Conclusion: nil},
		})
		if s.State != CIFailing || s.Failing != 1 || s.Running != 1 || s.Passing != 1 {
			t.Fatalf("unexpected summary: %+v", s)
		}
	})
	t.Run("running when no failure", func(t *testing.T) {
		s := SummarizeChecks([]RollupItem{
			{Typ: "CheckRun", Status: "COMPLETED", Conclusion: ptr("SUCCESS")},
			{Typ: "CheckRun", Status: "QUEUED", Conclusion: nil},
		})
		if s.State != CIRunning {
			t.Fatalf("want CIRunning, got %v", s.State)
		}
	})
	t.Run("all passing", func(t *testing.T) {
		s := SummarizeChecks([]RollupItem{
			{Typ: "CheckRun", Status: "COMPLETED", Conclusion: ptr("SUCCESS")},
			{Typ: "CheckRun", Status: "COMPLETED", Conclusion: ptr("SKIPPED")},
			{Typ: "CheckRun", Status: "COMPLETED", Conclusion: ptr("NEUTRAL")},
		})
		if s.State != CIPassing || s.Passing != 3 {
			t.Fatalf("unexpected: %+v", s)
		}
	})
	t.Run("status context pending", func(t *testing.T) {
		s := SummarizeChecks([]RollupItem{{Typ: "StatusContext", State: "PENDING"}})
		if s.State != CIPending {
			t.Fatalf("want CIPending, got %v", s.State)
		}
	})
	t.Run("cancelled and stale are not failures", func(t *testing.T) {
		s := SummarizeChecks([]RollupItem{
			{Typ: "CheckRun", Status: "COMPLETED", Conclusion: ptr("SUCCESS")},
			{Typ: "CheckRun", Status: "COMPLETED", Conclusion: ptr("CANCELLED")},
			{Typ: "CheckRun", Status: "COMPLETED", Conclusion: ptr("SKIPPED")},
			{Typ: "CheckRun", Status: "COMPLETED", Conclusion: ptr("STALE")},
		})
		if s.Failing != 0 {
			t.Fatalf("CANCELLED/STALE must not count as failing, got %+v", s)
		}
		if s.State != CIPassing {
			t.Fatalf("want passing, got %v", s.State)
		}
	})
}

func TestSortPRs(t *testing.T) {
	now := time.Now()
	prs := []PullRequest{
		mkPR(1, updatedAt(now.Add(-1*time.Hour)), draft),                              // draft, rank 5
		mkPR(2, updatedAt(now.Add(-2*time.Hour)), ciFail),                             // ci fail, rank 0
		mkPR(3, updatedAt(now.Add(-3*time.Hour)), ciPass, approved, mergeable, clean), // green, rank 4
		mkPR(4, updatedAt(now.Add(-4*time.Hour)), ciPass, reviewReq, mergeable),       // review, rank 2
		mkPR(5, updatedAt(now.Add(-5*time.Hour)), ciPass, changes, mergeable),         // changes, rank 1
		mkPR(6, updatedAt(now.Add(-6*time.Hour)), ciRun, approved, mergeable),         // running, rank 3
	}
	SortPRs(prs)
	// Expected rank order: ciFail(2), changes(5), review(4), running(6), green(3), draft(1)
	want := []int{2, 5, 4, 6, 3, 1}
	for i, w := range want {
		if prs[i].Number != w {
			t.Fatalf("position %d: got #%d, want #%d (full: %v)", i, prs[i].Number, w, numbers(prs))
		}
	}
}

func TestSortNewestUpdatedFirst(t *testing.T) {
	now := time.Now()
	a := mkPR(1, updatedAt(now.Add(-1*time.Hour)), ciFail)
	b := mkPR(2, updatedAt(now.Add(-2*time.Hour)), ciFail)
	prs := []PullRequest{b, a}
	SortPRs(prs)
	if prs[0].Number != 1 {
		t.Fatalf("expected newest first, got %v", numbers(prs))
	}
}

func numbers(prs []PullRequest) []int {
	out := make([]int, len(prs))
	for i, p := range prs {
		out[i] = p.Number
	}
	return out
}

func TestFilter(t *testing.T) {
	prs := []PullRequest{
		mkPR(100, func(p *PullRequest) { p.Title = "Fix login bug"; p.Head = "fix-login"; p.Labels = []string{"bug"} }),
		mkPR(200, func(p *PullRequest) {
			p.Title = "Add feature"
			p.Head = "feat"
			p.IsDraft = true
			p.CI = CISummary{State: CIFailing}
		}),
	}
	cases := []struct {
		name  string
		f     Filter
		match []int
	}{
		{"no filter", Filter{}, []int{100, 200}},
		{"by number", Filter{Query: "200"}, []int{200}},
		{"by title", Filter{Query: "login"}, []int{100}},
		{"by branch", Filter{Query: "feat"}, []int{200}},
		{"by label", Filter{Query: "bug"}, []int{100}},
		{"quick failing", Filter{Quick: QuickFailing}, []int{200}},
		{"quick drafts", Filter{Quick: QuickDrafts}, []int{200}},
		{"quick green none", Filter{Quick: QuickGreen}, []int{}},
		{"no match", Filter{Query: "zzz"}, []int{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []int
			for _, p := range prs {
				if c.f.Match(p) {
					got = append(got, p.Number)
				}
			}
			if !eq(got, c.match) {
				t.Fatalf("got %v, want %v", got, c.match)
			}
		})
	}
}

func eq(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCategoryDefaults(t *testing.T) {
	got := DefaultCategories()
	if len(got) != 3 || got[0] != CatActive || got[1] != CatWaiting || got[2] != CatParked {
		t.Fatalf("unexpected defaults: %+v", got)
	}
}

func TestCategoryByKey(t *testing.T) {
	customs := []Category{NewCategory("Project A")}
	// built-in lookup
	if c := CategoryByKey(customs, "waiting"); c != CatWaiting {
		t.Fatalf("want waiting, got %v", c)
	}
	// custom lookup
	if c := CategoryByKey(customs, "project-a"); c.Key != "project-a" || c.Title != "Project A" {
		t.Fatalf("custom lookup failed: %+v", c)
	}
	// unknown falls back to active
	if c := CategoryByKey(customs, "nope"); c != CatActive {
		t.Fatalf("want active fallback, got %v", c)
	}
}

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"Project A":   "project-a",
		"  Spaced  ":  "spaced",
		"Fix/It Now!": "fix-it-now",
		"!!!":         "category",
		"":            "category",
	}
	for in, want := range cases {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewCategory(t *testing.T) {
	c := NewCategory("Project A")
	if c.IsBuiltin() {
		t.Fatal("custom should not be builtin")
	}
	if !CatActive.IsBuiltin() {
		t.Fatal("active should be builtin")
	}
}
