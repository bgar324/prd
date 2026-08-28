package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/bgar324/prd/internal/model"
)

// repoState holds one repository's personal PR groups and their presentation.
type repoState struct {
	PRs     map[string]string `json:"prs"`               // PR number -> group key
	Customs []model.Category  `json:"customs,omitempty"` // user-created groups
	Order   []string          `json:"order,omitempty"`   // all visible group keys, in order
	Titles  map[string]string `json:"titles,omitempty"`  // renamed default group titles
}

func (r *repoState) ensure() {
	if r.PRs == nil {
		r.PRs = map[string]string{}
	}
}

func (r *repoState) categories() []model.Category {
	base := model.DefaultCategories()
	for i := range base {
		if title := r.Titles[base[i].Key]; title != "" {
			base[i].Title = title
		}
	}
	base = append(base, r.Customs...)
	if len(r.Order) == 0 {
		return base
	}
	byKey := make(map[string]model.Category, len(base))
	for _, c := range base {
		byKey[c.Key] = c
	}
	out := make([]model.Category, 0, len(r.Order))
	for _, key := range r.Order {
		if c, ok := byKey[key]; ok {
			out = append(out, c)
		}
	}
	return out
}

func (r *repoState) ensureOrder() {
	if len(r.Order) != 0 {
		return
	}
	for _, c := range r.categories() {
		r.Order = append(r.Order, c.Key)
	}
}

func (r *repoState) definedKey(key string) bool {
	for _, c := range model.DefaultCategories() {
		if c.Key == key {
			return true
		}
	}
	for _, c := range r.Customs {
		if c.Key == key {
			return true
		}
	}
	return false
}

func (r *repoState) visibleKey(key string) bool {
	if !r.definedKey(key) {
		return false
	}
	if len(r.Order) == 0 {
		return true
	}
	for _, visible := range r.Order {
		if visible == key {
			return true
		}
	}
	return false
}

func (r *repoState) firstVisibleKey() string {
	if len(r.Order) != 0 {
		for _, key := range r.Order {
			if r.definedKey(key) {
				return key
			}
		}
	}
	return model.CatActive.Key
}

// State is the persisted JSON document, keyed per repository so the same PR
// number in different repos (or across worktrees) never collides.
type State struct {
	Version int                   `json:"version"`
	Repos   map[string]*repoState `json:"repos"`

	path string `json:"-"`
	mu   sync.Mutex
}

const stateVersion = 3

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
		// Try the current {prs, customs, order, titles} shape first.
		var shaped struct {
			PRs     map[string]string `json:"prs"`
			Customs []model.Category  `json:"customs"`
			Order   []string          `json:"order"`
			Titles  map[string]string `json:"titles"`
		}
		if err := json.Unmarshal(raw, &shaped); err == nil && shaped.PRs != nil {
			for k, v := range shaped.PRs {
				rs.PRs[k] = normalizeKey(v)
			}
			rs.Customs = shaped.Customs
			rs.Order = shaped.Order
			rs.Titles = shaped.Titles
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
		Order   []string          `json:"order,omitempty"`
		Titles  map[string]string `json:"titles,omitempty"`
	}
	out := struct {
		Version int                `json:"version"`
		Repos   map[string]outRepo `json:"repos"`
	}{Version: stateVersion, Repos: map[string]outRepo{}}

	for repo, rs := range s.Repos {
		rs.ensure()
		row := outRepo{
			PRs:    map[string]string{},
			Order:  append([]string(nil), rs.Order...),
			Titles: rs.Titles,
		}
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

// Categories returns every visible group in the user's chosen order.
func (s *State) Categories(repo string) []model.Category {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rs, ok := s.Repos[repo]; ok {
		return rs.categories()
	}
	return model.DefaultCategories()
}

// CategoryFor returns a PR's group, falling back to the first visible group.
func (s *State) CategoryFor(repo string, number int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	rs, ok := s.Repos[repo]
	if !ok {
		return model.CatActive.Key
	}
	key := rs.PRs[strconv.Itoa(number)]
	if rs.visibleKey(key) {
		return key
	}
	return rs.firstVisibleKey()
}

// SetCategory assigns a PR to a visible group and persists it.
func (s *State) SetCategory(repo string, number int, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rs := s.repo(repo)
	if !rs.visibleKey(key) {
		return fmt.Errorf("unknown group: %s", key)
	}
	rs.PRs[strconv.Itoa(number)] = key
	return s.saveLocked()
}

// AddCategory creates a user group, or returns the group with the same title.
func (s *State) AddCategory(repo, title string) (model.Category, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return model.Category{}, fmt.Errorf("group name cannot be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rs := s.repo(repo)
	for _, existing := range rs.categories() {
		if strings.EqualFold(existing.Title, title) {
			return existing, nil
		}
	}

	c := model.NewCategory(title)
	keyUsed := func(key string) bool {
		for _, existing := range model.DefaultCategories() {
			if existing.Key == key {
				return true
			}
		}
		for _, existing := range rs.Customs {
			if existing.Key == key {
				return true
			}
		}
		return false
	}
	base := c.Key
	for suffix := 2; keyUsed(c.Key); suffix++ {
		c.Key = fmt.Sprintf("%s-%d", base, suffix)
	}
	rs.Customs = append(rs.Customs, c)
	if len(rs.Order) != 0 {
		rs.Order = append(rs.Order, c.Key)
	}
	if err := s.saveLocked(); err != nil {
		return model.Category{}, err
	}
	return c, nil
}

// RenameCategory changes a group's title without changing its stable key.
func (s *State) RenameCategory(repo, key, title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return fmt.Errorf("group name cannot be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rs := s.repo(repo)
	var target model.Category
	for _, c := range rs.categories() {
		if c.Key == key {
			target = c
		} else if strings.EqualFold(c.Title, title) {
			return fmt.Errorf("group already exists: %s", title)
		}
	}
	if target.Key == "" {
		return fmt.Errorf("unknown group: %s", key)
	}
	if target.IsDefault() {
		if rs.Titles == nil {
			rs.Titles = map[string]string{}
		}
		rs.Titles[key] = title
	} else {
		for i := range rs.Customs {
			if rs.Customs[i].Key == key {
				rs.Customs[i].Title = title
				break
			}
		}
	}
	return s.saveLocked()
}

// MoveCategory shifts a group by one position in the persisted order.
func (s *State) MoveCategory(repo, key string, delta int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rs := s.repo(repo)
	rs.ensureOrder()
	from := -1
	for i, candidate := range rs.Order {
		if candidate == key {
			from = i
			break
		}
	}
	to := from + delta
	if from < 0 {
		return fmt.Errorf("unknown group: %s", key)
	}
	if to < 0 || to >= len(rs.Order) {
		return nil
	}
	rs.Order[from], rs.Order[to] = rs.Order[to], rs.Order[from]
	return s.saveLocked()
}

// DeleteCategory removes any group and moves its PRs to the first remaining one.
func (s *State) DeleteCategory(repo, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rs, ok := s.Repos[repo]
	if !ok {
		return fmt.Errorf("unknown group: %s", key)
	}
	cats := rs.categories()
	if len(cats) <= 1 {
		return fmt.Errorf("at least one group is required")
	}
	index := -1
	for i, c := range cats {
		if c.Key == key {
			index = i
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("unknown group: %s", key)
	}
	fallback := cats[0].Key
	if index == 0 {
		fallback = cats[1].Key
	}

	rs.ensureOrder()
	for i, ordered := range rs.Order {
		if ordered == key {
			rs.Order = append(rs.Order[:i], rs.Order[i+1:]...)
			break
		}
	}
	if cats[index].IsDefault() {
		delete(rs.Titles, key)
	} else {
		for i, c := range rs.Customs {
			if c.Key == key {
				rs.Customs = append(rs.Customs[:i], rs.Customs[i+1:]...)
				break
			}
		}
	}
	for number, group := range rs.PRs {
		if group == key {
			rs.PRs[number] = fallback
		}
	}
	return s.saveLocked()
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
