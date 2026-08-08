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

// repoState holds one repository's personal state: each tracked PR's category
// key plus any user-defined custom categories (ordered).
type repoState struct {
	PRs     map[string]string `json:"prs"`               // PR number -> category key
	Customs []model.Category  `json:"customs,omitempty"` // ordered custom categories
}

func (r *repoState) ensure() {
	if r.PRs == nil {
		r.PRs = map[string]string{}
	}
}

// State is the persisted JSON document, keyed per repository so the same PR
// number in different repos (or across worktrees) never collides.
type State struct {
	Version int                   `json:"version"`
	Repos   map[string]*repoState `json:"repos"`

	path string `json:"-"`
	mu   sync.Mutex
}

const stateVersion = 2

// Load reads state from path. A missing file yields empty state. A malformed
// file yields empty state (with an error) rather than bricking the app. The
// v0.1 schema (repo -> {number -> key}) is migrated transparently.
func Load(path string) (*State, error) {
	s := &State{Version: stateVersion, Repos: map[string]*repoState{}, path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return s, fmt.Errorf("read state: %w", err)
	}

	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		// Maybe a bare legacy repo->number->key map.
		var legacy map[string]map[string]string
		if err2 := json.Unmarshal(data, &legacy); err2 == nil && len(legacy) > 0 {
			for repo, prs := range legacy {
				rs := &repoState{PRs: map[string]string{}}
				for k, v := range prs {
					rs.PRs[k] = normalizeKey(v)
				}
				s.Repos[repo] = rs
			}
			return s, nil
		}
		return s, fmt.Errorf("parse state: %w", err)
	}

	reposRaw, ok := top["repos"]
	if !ok {
		return s, nil
	}
	var repos map[string]json.RawMessage
	if err := json.Unmarshal(reposRaw, &repos); err != nil {
		return s, fmt.Errorf("parse repos: %w", err)
	}
	for repo, raw := range repos {
		rs := &repoState{PRs: map[string]string{}}
		// Try the new {prs, customs} shape first.
		var shaped struct {
			PRs     map[string]string `json:"prs"`
			Customs []model.Category  `json:"customs"`
		}
		if err := json.Unmarshal(raw, &shaped); err == nil && shaped.PRs != nil {
			for k, v := range shaped.PRs {
				rs.PRs[k] = normalizeKey(v)
			}
			rs.Customs = shaped.Customs
		} else {
			// Legacy v0.1: raw is {number -> key}.
			var flat map[string]string
			if err := json.Unmarshal(raw, &flat); err == nil {
				for k, v := range flat {
					rs.PRs[k] = normalizeKey(v)
				}
			}
		}
		s.Repos[repo] = rs
	}
	return s, nil
}

// normalizeKey maps a possibly-legacy value onto a key. Empty/unknown -> active.
func normalizeKey(v string) string {
	if v == "" {
		return "active"
	}
	return v
}

// Save writes state atomically with stable ordering.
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
	defer os.Remove(tmpName)

	type outCustom struct {
		Key   string `json:"key"`
		Title string `json:"title"`
	}
	type outRepo struct {
		PRs     map[string]string `json:"prs"`
		Customs []outCustom       `json:"customs,omitempty"`
	}
	out := struct {
		Version int                `json:"version"`
		Repos   map[string]outRepo `json:"repos"`
	}{Version: stateVersion, Repos: map[string]outRepo{}}

	for repo, rs := range s.Repos {
		rs.ensure()
		row := outRepo{PRs: map[string]string{}}
		// sorted PR keys for stable output
		keys := make([]string, 0, len(rs.PRs))
		for k := range rs.PRs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			row.PRs[k] = rs.PRs[k]
		}
		for _, c := range rs.Customs {
			row.Customs = append(row.Customs, outCustom{Key: c.Key, Title: c.Title})
		}
		out.Repos[repo] = row
	}

	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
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

// repo returns the state for a repo, creating it if needed. Caller must hold mu
// or use the public methods.
func (s *State) repo(repo string) *repoState {
	rs, ok := s.Repos[repo]
	if !ok {
		rs = &repoState{PRs: map[string]string{}}
		s.Repos[repo] = rs
	}
	return rs
}

// Categories returns the ordered list of categories for a repo: built-ins first,
// then the user's custom ones.
func (s *State) Categories(repo string) []model.Category {
	s.mu.Lock()
	defer s.mu.Unlock()
	rs, ok := s.Repos[repo]
	out := append([]model.Category(nil), model.DefaultCategories()...)
	if ok {
		out = append(out, rs.Customs...)
	}
	return out
}

// CategoryFor returns the saved category key for a PR (default "active").
func (s *State) CategoryFor(repo string, number int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rs, ok := s.Repos[repo]; ok {
		if key, ok := rs.PRs[strconv.Itoa(number)]; ok && key != "" {
			return key
		}
	}
	return model.CatActive.Key
}

// SetCategory assigns a PR to a category key and persists.
func (s *State) SetCategory(repo string, number int, key string) error {
	s.mu.Lock()
	rs := s.repo(repo)
	rs.PRs[strconv.Itoa(number)] = key
	err := s.saveLocked()
	s.mu.Unlock()
	return err
}

// AddCustomCategory creates a custom category from a title. If an existing
// custom category (or built-in) already has the derived key, it is returned
// as-is (idempotent). Reserved built-in keys cannot be created.
func (s *State) AddCustomCategory(repo, title string) (model.Category, error) {
	c := model.NewCategory(title)
	if c.IsBuiltin() {
		return model.Category{}, fmt.Errorf("reserved category name: %s", title)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rs := s.repo(repo)
	for _, existing := range rs.Customs {
		if existing.Key == c.Key {
			return existing, nil
		}
	}
	rs.Customs = append(rs.Customs, c)
	if err := s.saveLocked(); err != nil {
		return model.Category{}, err
	}
	return c, nil
}

// DeleteCustomCategory removes a custom category and reassigns every PR in it
// back to active. Built-ins cannot be deleted.
func (s *State) DeleteCustomCategory(repo, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rs, ok := s.Repos[repo]
	if !ok {
		return nil
	}
	kept := rs.Customs[:0]
	deleted := false
	for _, c := range rs.Customs {
		if c.Key == key {
			deleted = true
			continue
		}
		kept = append(kept, c)
	}
	if !deleted {
		return nil
	}
	rs.Customs = kept
	for n, k := range rs.PRs {
		if k == key {
			rs.PRs[n] = model.CatActive.Key
		}
	}
	return s.saveLocked()
}

// CustomCategories returns just the user-defined custom categories for a repo.
func (s *State) CustomCategories(repo string) []model.Category {
	s.mu.Lock()
	defer s.mu.Unlock()
	rs, ok := s.Repos[repo]
	if !ok {
		return nil
	}
	return append([]model.Category(nil), rs.Customs...)
}

// Cleanup drops saved categories for PRs that are no longer open.
func (s *State) Cleanup(repo string, openNumbers []int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rs, ok := s.Repos[repo]
	if !ok {
		return
	}
	open := make(map[int]bool, len(openNumbers))
	for _, n := range openNumbers {
		open[n] = true
	}
	for key := range rs.PRs {
		n, err := strconv.Atoi(key)
		if err != nil || !open[n] {
			delete(rs.PRs, key)
		}
	}
}

// ReposSorted returns repo keys sorted (debug/listing).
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
