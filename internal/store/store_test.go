package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bgar324/prd/internal/model"
)

func tempState(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "state.json")
}

func TestCategoryPersistenceAndDefault(t *testing.T) {
	s, _ := Load(tempState(t))
	repo := "github.com/owner/repo"

	if got := s.CategoryFor(repo, 42); got != "active" {
		t.Fatalf("default want active, got %q", got)
	}
	if err := s.SetCategory(repo, 42, "waiting"); err != nil {
		t.Fatal(err)
	}
	if got := s.CategoryFor(repo, 42); got != "waiting" {
		t.Fatalf("want waiting, got %q", got)
	}
}

func TestPerRepoIsolation(t *testing.T) {
	s, _ := Load(tempState(t))
	_ = s.SetCategory("github.com/a/r", 7, "parked")
	_ = s.SetCategory("github.com/b/r", 7, "waiting")
	if got := s.CategoryFor("github.com/a/r", 7); got != "parked" {
		t.Fatalf("repo a want parked, got %q", got)
	}
	if got := s.CategoryFor("github.com/b/r", 7); got != "waiting" {
		t.Fatalf("repo b want waiting, got %q", got)
	}
}

func TestSaveReloadRoundTrip(t *testing.T) {
	path := tempState(t)
	s, _ := Load(path)
	_ = s.SetCategory("github.com/o/r", 100, "parked")

	reloaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.CategoryFor("github.com/o/r", 100); got != "parked" {
		t.Fatalf("after reload want parked, got %q", got)
	}
}

func TestMigratesLegacyV01(t *testing.T) {
	// The v0.1 schema was {version, repos: {repo: {number: key}}}.
	legacy := `{"version":1,"repos":{"github.com/o/r":{"7":"waiting","8":"parked"}}}`
	path := tempState(t)
	_ = os.WriteFile(path, []byte(legacy), 0o644)

	s, err := Load(path)
	if err != nil {
		t.Fatalf("legacy load should succeed: %v", err)
	}
	if got := s.CategoryFor("github.com/o/r", 7); got != "waiting" {
		t.Fatalf("legacy #7 want waiting, got %q", got)
	}
	if got := s.CategoryFor("github.com/o/r", 8); got != "parked" {
		t.Fatalf("legacy #8 want parked, got %q", got)
	}
}

func TestCustomCategories(t *testing.T) {
	s, _ := Load(tempState(t))
	repo := "github.com/o/r"

	c, err := s.AddCustomCategory(repo, "Project A")
	if err != nil {
		t.Fatal(err)
	}
	if c.Key != "project-a" || c.Title != "Project A" {
		t.Fatalf("unexpected category: %+v", c)
	}
	// Idempotent: same title returns the same key, no duplicate.
	c2, _ := s.AddCustomCategory(repo, "Project A")
	if c2.Key != c.Key {
		t.Fatalf("expected idempotent add, got %+v", c2)
	}
	cats := s.Categories(repo)
	// 3 built-ins + 1 custom
	if len(cats) != 4 || cats[3].Key != "project-a" {
		t.Fatalf("categories: %+v", cats)
	}

	if err := s.SetCategory(repo, 5, "project-a"); err != nil {
		t.Fatal(err)
	}
	if got := s.CategoryFor(repo, 5); got != "project-a" {
		t.Fatalf("want project-a, got %q", got)
	}

	// Deleting reassigns members back to active.
	if err := s.DeleteCustomCategory(repo, "project-a"); err != nil {
		t.Fatal(err)
	}
	if got := s.CategoryFor(repo, 5); got != "active" {
		t.Fatalf("after delete want active, got %q", got)
	}
	if len(s.Categories(repo)) != 3 {
		t.Fatalf("custom should be gone, got %+v", s.Categories(repo))
	}
}

func TestCannotCreateBuiltin(t *testing.T) {
	s, _ := Load(tempState(t))
	if _, err := s.AddCustomCategory("github.com/o/r", "Active"); err == nil {
		t.Fatal("expected error creating reserved name")
	}
}

func TestSaveProducesStableJSON(t *testing.T) {
	path := tempState(t)
	s, _ := Load(path)
	_ = s.SetCategory("github.com/o/r", 1, "active")
	_, _ = s.AddCustomCategory("github.com/o/r", "Project A")
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `"customs"`) {
		t.Fatalf("expected customs in output, got:\n%s", string(data))
	}
}

func TestCleanupDropsStale(t *testing.T) {
	s, _ := Load(tempState(t))
	repo := "github.com/o/r"
	_ = s.SetCategory(repo, 1, "active")
	_ = s.SetCategory(repo, 2, "waiting")
	_ = s.SetCategory(repo, 3, "parked")
	s.Cleanup(repo, []int{1, 3})
	if got := s.CategoryFor(repo, 2); got != "active" {
		t.Fatalf("stale entry should default to active, got %q", got)
	}
	if got := s.CategoryFor(repo, 3); got != "parked" {
		t.Fatalf("open entry should remain parked, got %q", got)
	}
}

func TestLoadMalformedIsNonFatal(t *testing.T) {
	path := tempState(t)
	_ = os.WriteFile(path, []byte("{not valid json"), 0o644)
	s, err := Load(path)
	if err == nil {
		t.Fatal("expected error for malformed JSON")
	}
	if got := s.CategoryFor("github.com/o/r", 1); got != "active" {
		t.Fatalf("malformed should yield empty state, got %q", got)
	}
}

func TestLoadMissingFileIsEmpty(t *testing.T) {
	s, err := Load(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Repos) != 0 {
		t.Fatalf("expected empty state, got %d repos", len(s.Repos))
	}
}

// ensure model import is used even if the suite trims references later.
var _ = model.CatActive
