package store

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/bgar324/prd/internal/model"
)

func tempState(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	return filepath.Join(dir, "state.json")
}

func TestCategoryPersistenceAndDefault(t *testing.T) {
	s, _ := Load(tempState(t))
	repo := "github.com/owner/repo"

	// Unknown PR defaults to active.
	if got := s.CategoryFor(repo, 42); got != model.CategoryActive {
		t.Fatalf("default want active, got %v", got)
	}
	if err := s.SetCategory(repo, 42, model.CategoryWaiting); err != nil {
		t.Fatal(err)
	}
	if got := s.CategoryFor(repo, 42); got != model.CategoryWaiting {
		t.Fatalf("want waiting, got %v", got)
	}
}

func TestPerRepoIsolation(t *testing.T) {
	s, _ := Load(tempState(t))
	// Same PR number in two repos must not collide.
	_ = s.SetCategory("github.com/a/r", 7, model.CategoryParked)
	_ = s.SetCategory("github.com/b/r", 7, model.CategoryWaiting)
	if got := s.CategoryFor("github.com/a/r", 7); got != model.CategoryParked {
		t.Fatalf("repo a want parked, got %v", got)
	}
	if got := s.CategoryFor("github.com/b/r", 7); got != model.CategoryWaiting {
		t.Fatalf("repo b want waiting, got %v", got)
	}
}

func TestSaveReloadRoundTrip(t *testing.T) {
	path := tempState(t)
	s, _ := Load(path)
	_ = s.SetCategory("github.com/o/r", 100, model.CategoryParked)

	reloaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.CategoryFor("github.com/o/r", 100); got != model.CategoryParked {
		t.Fatalf("after reload want parked, got %v", got)
	}
}

func TestSaveProducesStableJSON(t *testing.T) {
	path := tempState(t)
	s, _ := Load(path)
	_ = s.SetCategory("github.com/o/r", 1, model.CategoryActive)
	_ = s.SetCategory("github.com/o/r", 2, model.CategoryWaiting)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	// Schema documented to the user.
	want := `"github.com/o/r": {`
	if !contains(string(data), want) {
		t.Fatalf("expected repo key in output, got:\n%s", string(data))
	}
}

func TestCleanupDropsStale(t *testing.T) {
	s, _ := Load(tempState(t))
	repo := "github.com/o/r"
	_ = s.SetCategory(repo, 1, model.CategoryActive)
	_ = s.SetCategory(repo, 2, model.CategoryWaiting)
	_ = s.SetCategory(repo, 3, model.CategoryParked)
	// Only 1 and 3 are still open; 2 was merged.
	s.Cleanup(repo, []int{1, 3})
	if got := s.CategoryFor(repo, 2); got != model.CategoryActive {
		t.Fatalf("stale entry should default to active after cleanup, got %v", got)
	}
	if got := s.CategoryFor(repo, 1); got != model.CategoryActive {
		t.Fatalf("open entry 1 should remain, got %v", got)
	}
	if got := s.CategoryFor(repo, 3); got != model.CategoryParked {
		t.Fatalf("open entry 3 should remain parked, got %v", got)
	}
}

func TestLoadMalformedIsNonFatal(t *testing.T) {
	path := tempState(t)
	_ = os.WriteFile(path, []byte("{not valid json"), 0o644)
	s, err := Load(path)
	if err == nil {
		t.Fatal("expected an error for malformed JSON")
	}
	// Still usable: returns empty state.
	if got := s.CategoryFor("github.com/o/r", 1); got != model.CategoryActive {
		t.Fatalf("malformed load should yield empty state, got %v", got)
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

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
