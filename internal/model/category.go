package model

import "fmt"

// Category is a personal, locally-persisted bucket the user files a PR into.
// It is independent of GitHub-derived state.
type Category int

const (
	CategoryActive Category = iota
	CategoryWaiting
	CategoryParked
	CategoryDone // optional fourth bucket; merged/closed PRs drop automatically

	categoryCount
)

// Key is the stable string used in persisted JSON. Never change existing values.
func (c Category) Key() string {
	switch c {
	case CategoryActive:
		return "active"
	case CategoryWaiting:
		return "waiting"
	case CategoryParked:
		return "parked"
	case CategoryDone:
		return "done"
	default:
		return "active"
	}
}

// Title is the human-facing label shown in section headers.
func (c Category) Title() string {
	switch c {
	case CategoryActive:
		return "ACTIVE"
	case CategoryWaiting:
		return "WAITING"
	case CategoryParked:
		return "PARKED"
	case CategoryDone:
		return "DONE"
	default:
		return "ACTIVE"
	}
}

// Digit returns the 1/2/3 hotkey mapped to this category, or "" for Done.
func (c Category) Digit() string {
	switch c {
	case CategoryActive:
		return "1"
	case CategoryWaiting:
		return "2"
	case CategoryParked:
		return "3"
	default:
		return ""
	}
}

// Next / Prev move between the three primary categories (Done is excluded from
// h/l cycling to avoid accidental archiving).
func (c Category) Next() Category {
	switch c {
	case CategoryActive:
		return CategoryWaiting
	case CategoryWaiting:
		return CategoryParked
	default:
		return CategoryParked
	}
}

func (c Category) Prev() Category {
	switch c {
	case CategoryParked:
		return CategoryWaiting
	case CategoryWaiting:
		return CategoryActive
	default:
		return CategoryActive
	}
}

// ParseCategory decodes a persisted key. Returns ok=false for unknown values.
func ParseCategory(s string) (Category, bool) {
	switch s {
	case "active", "":
		return CategoryActive, true
	case "waiting":
		return CategoryWaiting, true
	case "parked":
		return CategoryParked, true
	case "done":
		return CategoryDone, true
	default:
		return CategoryActive, false
	}
}

// AllCategories returns the primary display categories in order.
func AllCategories() []Category {
	return []Category{CategoryActive, CategoryWaiting, CategoryParked}
}

func (c Category) String() string { return fmt.Sprintf("Category(%s)", c.Key()) }
