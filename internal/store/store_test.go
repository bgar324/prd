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

func TestGroupManagementPersists(t *testing.T) {
	path := tempState(t)
	s, _ := Load(path)
	repo := "github.com/o/r"

	project, err := s.AddCategory(repo, "Project A")
	if err != nil {
		t.Fatal(err)
	}
	if same, err := s.AddCategory(repo, "project a"); err != nil || same.Key != project.Key {
		t.Fatalf("duplicate add = %+v, %v", same, err)
	}
	if err := s.SetCategory(repo, 6, "waiting"); err != nil {
		t.Fatal(err)
	}
	if err := s.RenameCategory(repo, "waiting", "IN REVIEW"); err != nil {
		t.Fatal(err)
	}
	if got := s.CategoryFor(repo, 6); got != "waiting" {
		t.Fatalf("rename changed stable group key to %q", got)
	}
	if err := s.MoveCategory(repo, project.Key, -1); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCategory(repo, 5, "active"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCategory(repo, "active"); err != nil {
		t.Fatal(err)
	}
	if got := s.CategoryFor(repo, 5); got != "waiting" {
		t.Fatalf("deleted group's PR should move to waiting, got %q", got)
	}

	reloaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cats := reloaded.Categories(repo)
	if len(cats) != 3 ||
		cats[0].Key != "waiting" || cats[0].Title != "IN REVIEW" ||
		cats[1].Key != project.Key || cats[2].Key != "parked" {
		t.Fatalf("unexpected persisted groups: %+v", cats)
	}
	if got := reloaded.CategoryFor(repo, 6); got != "waiting" {
		t.Fatalf("renamed group assignment did not persist: %q", got)
	}

	if err := reloaded.DeleteCategory(repo, "waiting"); err != nil {
		t.Fatal(err)
	}
	if err := reloaded.DeleteCategory(repo, project.Key); err != nil {
		t.Fatal(err)
	}
	if err := reloaded.DeleteCategory(repo, "parked"); err == nil {
		t.Fatal("expected final group deletion to be rejected")
	}
}

func TestGroupNamesAreValidated(t *testing.T) {
	s, _ := Load(tempState(t))
	repo := "github.com/o/r"
	if _, err := s.AddCategory(repo, " "); err == nil {
		t.Fatal("expected empty group name to be rejected")
	}
	if err := s.RenameCategory(repo, "active", "waiting"); err == nil {
		t.Fatal("expected duplicate group name to be rejected")
	}
	if err := s.SetCategory(repo, 1, "missing"); err == nil {
		t.Fatal("expected unknown group assignment to be rejected")
	}
}

func TestSaveProducesStableJSON(t *testing.T) {
	path := tempState(t)
	s, _ := Load(path)
	_ = s.SetCategory("github.com/o/r", 1, "active")
	_, _ = s.AddCategory("github.com/o/r", "Project A")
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
