package model

import (
	"regexp"
	"strings"
)

// Category is a personal PR group. Key is stable identity; Title is editable.
type Category struct {
	Key   string
	Title string
}

// Default groups seed repositories that have not been customized yet.
var (
	CatActive  = Category{Key: "active", Title: "ACTIVE"}
	CatWaiting = Category{Key: "waiting", Title: "WAITING"}
	CatParked  = Category{Key: "parked", Title: "PARKED"}
	CatDone    = Category{Key: "done", Title: "DONE"}
)

// DefaultCategories returns the initial ordered group set.
func DefaultCategories() []Category {
	return []Category{CatActive, CatWaiting, CatParked}
}

// IsDefault reports whether a key belongs to the initial group set.
func (c Category) IsDefault() bool {
	switch c.Key {
	case "active", "waiting", "parked", "done":
		return true
	}
	return false
}

// NewCategory creates a group from a display title, deriving a slug key.
func NewCategory(title string) Category {
	title = strings.TrimSpace(title)
	return Category{Key: slug(title), Title: title}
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
