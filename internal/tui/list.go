package tui

import (
	"github.com/bgar324/prd/internal/model"
)

// Layout constants shared between the viewport math and the renderer.
const (
	headerHeight = 2 // repo/title line + horizontal rule
	footerHeight = 2 // horizontal rule + keymap hint line
)

// categories is the ordered category list for the current repo: built-ins first,
// then the user's custom categories.
func (m Model) categories() []model.Category {
	return m.store.Categories(m.repo.Key)
}

// categoryOf returns the saved category key for a PR (default "active").
func (m Model) categoryOf(p model.PullRequest) string {
	return m.store.CategoryFor(m.repo.Key, p.Number)
}

// rebuild recomputes the visible, categorized, sorted flat list and restores
// selection by PR number (stable across refreshes and filtering).
func (m *Model) rebuild() {
	cats := m.categories()
	items := make([]item, 0, len(m.prs))
	for _, cat := range cats {
		if cat.Key == "done" { // DONE isn't shown for open PRs
			continue
		}
		var group []model.PullRequest
		for _, p := range m.prs {
			if !m.filter.Match(p) {
				continue
			}
			if m.categoryOf(p) != cat.Key {
				continue
			}
			group = append(group, p)
		}
		model.SortPRs(group)
		for i := range group {
			items = append(items, item{pr: group[i], cat: cat.Key})
		}
	}
	m.items = items
	if len(m.items) > 0 && m.curIdx() < 0 {
		m.selNum = m.items[0].pr.Number
	}
	m.ensureVisible()
}

// curIdx returns the index of the selected PR number, or -1 if absent.
func (m Model) curIdx() int {
	for i, it := range m.items {
		if it.pr.Number == m.selNum {
			return i
		}
	}
	return -1
}

// selected returns the currently selected PR, if any.
func (m Model) selected() (model.PullRequest, bool) {
	i := m.curIdx()
	if i < 0 {
		return model.PullRequest{}, false
	}
	return m.items[i].pr, true
}

// moveSelection shifts selection by delta items, clamped to the list bounds.
func (m *Model) moveSelection(delta int) {
	if len(m.items) == 0 {
		return
	}
	i := m.curIdx()
	if i < 0 {
		i = 0
	}
	if i += delta; i < 0 {
		i = 0
	}
	if i >= len(m.items) {
		i = len(m.items) - 1
	}
	m.selNum = m.items[i].pr.Number
	m.ensureVisible()
}

// moveSelectionCategory shifts the selected PR to the previous/next category in
// the ordered list (used by h/l).
func (m *Model) moveSelectionCategory(delta int) {
	p, ok := m.selected()
	if !ok {
		return
	}
	cats := m.categories()
	cur := m.categoryOf(p)
	for i, c := range cats {
		if c.Key == cur {
			j := i + delta
			if j < 0 {
				j = 0
			}
			if j >= len(cats) {
				j = len(cats) - 1
			}
			m.setCategorized(cats[j].Key)
			return
		}
	}
}

// setCategorized assigns the selected PR to a category key and persists it.
func (m *Model) setCategorized(key string) {
	p, ok := m.selected()
	if !ok {
		return
	}
	_ = m.store.SetCategory(m.repo.Key, p.Number, key)
	m.rebuild()
}

// contentHeight is the number of terminal rows available for the PR list.
func (m Model) contentHeight() int {
	h := m.height - headerHeight - footerHeight
	if h < 4 {
		h = 4
	}
	return h
}

// ensureVisible adjusts the line-based scroll offset so the selected item's
// two-line row remains fully on screen.
func (m *Model) ensureVisible() {
	if len(m.items) == 0 {
		m.offset = 0
		return
	}
	start := m.itemStartLine()
	end := start + 1 // each item renders as two lines
	ch := m.contentHeight()
	if m.offset > start {
		m.offset = start
	}
	if m.offset < end-ch+1 {
		m.offset = end - ch + 1
	}
	if m.offset < 0 {
		m.offset = 0
	}
}

// itemStartLine computes the rendered-line index of the selected item's first
// line, mirroring the renderer's layout (section header + blank separator +
// two lines per item).
func (m Model) itemStartLine() int {
	idx := m.curIdx()
	if idx < 0 {
		return 0
	}
	line := 0
	prevCat := ""
	for i := 0; i <= idx; i++ {
		it := m.items[i]
		if it.cat != prevCat {
			if prevCat != "" {
				line++ // blank line between sections
			}
			line++ // section header
			prevCat = it.cat
		}
		if i == idx {
			return line
		}
		line += 2 // item row (title + status)
	}
	return line
}
