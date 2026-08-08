package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"

	"github.com/bgar324/prd/internal/model"
)

// State is the persisted JSON document. Categories are keyed by repository,
// then by PR number (as a string), so the same PR number in different repos
// never collides — important for multi-repo and worktree use.
type State struct {
	Version int                                  `json:"version"`
	Repos   map[string]map[string]model.Category `json:"repos"`

	path string `json:"-"`
	mu   sync.Mutex
}

const stateVersion = 1

// Load reads state from the given path. A missing file yields empty state.
// A malformed file yields empty state rather than a fatal error, so a bad edit
// never bricks the dashboard.
func Load(path string) (*State, error) {
	s := &State{Version: stateVersion, Repos: map[string]map[string]model.Category{}, path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return s, fmt.Errorf("read state: %w", err)
	}
	// Tolerate a legacy schema where the top level was a map of repo->number->cat
	// by decoding into a flexible intermediate first.
	var raw struct {
		Version int                          `json:"version"`
		Repos   map[string]map[string]string `json:"repos"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		// Fall back: treat the whole document as a bare repo->number->string map.
		var legacy map[string]map[string]string
		if err2 := json.Unmarshal(data, &legacy); err2 == nil && len(legacy) > 0 {
			raw.Repos = legacy
		} else {
			return s, fmt.Errorf("parse state: %w", err)
		}
	}
	for repo, prs := range raw.Repos {
		s.Repos[repo] = map[string]model.Category{}
		for num, key := range prs {
			cat, _ := model.ParseCategory(key)
			s.Repos[repo][num] = cat
		}
	}
	return s, nil
}

// Save writes state atomically (temp file + rename) with stable ordering so
// diffs stay minimal.
func (s *State) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked()
}

func (s *State) saveLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".prd-state-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op if rename succeeded

	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	// Emit string keys for stable, human-readable output.
	out := struct {
		Version int                          `json:"version"`
		Repos   map[string]map[string]string `json:"repos"`
	}{Version: stateVersion, Repos: map[string]map[string]string{}}
	for repo, prs := range s.Repos {
		row := map[string]string{}
		for num, cat := range prs {
			row[num] = cat.Key()
		}
		out.Repos[repo] = row
	}
	if err := enc.Encode(out); err != nil {
		tmp.Close()
		return fmt.Errorf("encode: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("rename: %w", err)
	}
	return nil
}

// CategoryFor returns the saved category for a PR, defaulting to Active.
func (s *State) CategoryFor(repo string, number int) model.Category {
	s.mu.Lock()
	defer s.mu.Unlock()
	if prs, ok := s.Repos[repo]; ok {
		if cat, ok := prs[strconv.Itoa(number)]; ok {
			return cat
		}
	}
	return model.CategoryActive
}

// SetCategory records a category and persists immediately.
func (s *State) SetCategory(repo string, number int, cat model.Category) error {
	s.mu.Lock()
	if s.Repos[repo] == nil {
		s.Repos[repo] = map[string]model.Category{}
	}
	s.Repos[repo][strconv.Itoa(number)] = cat
	err := s.saveLocked()
	s.mu.Unlock()
	return err
}

// Cleanup drops saved categories for PRs that are no longer open, keeping the
// state file from growing without bound. Only the given repo is pruned, and
// only against the supplied set of currently-open PR numbers.
func (s *State) Cleanup(repo string, openNumbers []int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prs, ok := s.Repos[repo]
	if !ok {
		return
	}
	open := make(map[int]bool, len(openNumbers))
	for _, n := range openNumbers {
		open[n] = true
	}
	changed := false
	for key := range prs {
		n, err := strconv.Atoi(key)
		if err != nil || !open[n] {
			delete(prs, key)
			changed = true
		}
	}
	if changed && len(prs) == 0 {
		delete(s.Repos, repo)
	}
}

// ReposSorted returns repo keys sorted for deterministic listing/debugging.
func (s *State) ReposSorted() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.Repos))
	for k := range s.Repos {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
