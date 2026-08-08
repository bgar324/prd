package model

import (
	"regexp"
	"strings"
)

// Category is a personal bucket a PR is filed into. The three built-ins are
// always present; users can add arbitrary custom categories (e.g. "Project A")
// per repository. Identity is the stable Key; Title is what renders.
type Category struct {
	Key   string
	Title string
}

// Built-in categories. Keys are stable and must never change.
var (
	CatActive  = Category{Key: "active", Title: "ACTIVE"}
	CatWaiting = Category{Key: "waiting", Title: "WAITING"}
	CatParked  = Category{Key: "parked", Title: "PARKED"}
	CatDone    = Category{Key: "done", Title: "DONE"}
)

// DefaultCategories is the always-present ordered set shown first.
func DefaultCategories() []Category {
	return []Category{CatActive, CatWaiting, CatParked}
}

// IsBuiltin reports whether a key is one of the reserved built-ins.
func (c Category) IsBuiltin() bool {
	switch c.Key {
	case "active", "waiting", "parked", "done":
		return true
	}
	return false
}

// NewCategory creates a custom category from a display title, deriving a stable
// slug key. Duplicate titles yield the same key (deduped by the store).
func NewCategory(title string) Category {
	title = strings.TrimSpace(title)
	return Category{Key: slug(title), Title: title}
}

// CategoryByKey looks up a category among built-ins + customs by key. Falls back
// to Active when unknown (e.g. a stale entry for a since-deleted custom).
func CategoryByKey(customs []Category, key string) Category {
	for _, c := range DefaultCategories() {
		if c.Key == key {
			return c
		}
	}
	for _, c := range customs {
		if c.Key == key {
			return c
		}
	}
	return CatActive
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// slug turns a title into a lowercase ascii key, e.g. "Project A" -> "project-a".
func slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = nonAlnum.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "category"
	}
	return s
}

func (c Category) String() string { return c.Title }
