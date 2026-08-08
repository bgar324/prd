package model

import (
	"strconv"
	"strings"
)

// QuickView is a one-key status filter applied on top of a text query.
type QuickView int

const (
	QuickNone QuickView = iota
	QuickAll
	QuickFailing
	QuickRunning
	QuickReview
	QuickGreen
	QuickDrafts
)

func (q QuickView) Label() string {
	switch q {
	case QuickAll:
		return "all"
	case QuickFailing:
		return "failing"
	case QuickRunning:
		return "running"
	case QuickReview:
		return "review"
	case QuickGreen:
		return "green"
	case QuickDrafts:
		return "drafts"
	default:
		return ""
	}
}

// Filter holds the active text query and optional quick view.
type Filter struct {
	Query string
	Quick QuickView
}

// Active reports whether the filter would reduce the result set.
func (f Filter) Active() bool {
	return strings.TrimSpace(f.Query) != "" || f.Quick != QuickNone
}

// Match reports whether a PR passes the filter.
func (f Filter) Match(p PullRequest) bool {
	if f.Quick != QuickNone && !f.matchQuick(p) {
		return false
	}
	q := strings.TrimSpace(f.Query)
	if q == "" {
		return true
	}
	if qi, err := strconv.Atoi(q); err == nil && p.Number == qi {
		return true
	}
	ql := strings.ToLower(q)
	return containsFold(p.Title, ql) ||
		containsFold(p.Head, ql) ||
		containsFold(p.Base, ql) ||
		containsFold(p.Author, ql) ||
		anyLabel(p.Labels, ql)
}

func (f Filter) matchQuick(p PullRequest) bool {
	switch f.Quick {
	case QuickAll:
		return true
	case QuickFailing:
		return p.Badge() == BadgeCIFail || p.Badge() == BadgeConflict
	case QuickRunning:
		return p.Badge() == BadgeRunning || p.Badge() == BadgePending
	case QuickReview:
		return p.Badge() == BadgeReview || p.Badge() == BadgeChanges
	case QuickGreen:
		return p.Badge() == BadgeGreen
	case QuickDrafts:
		return p.IsDraft
	default:
		return true
	}
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), sub)
}

func anyLabel(labels []string, sub string) bool {
	for _, l := range labels {
		if containsFold(l, sub) {
			return true
		}
	}
	return false
}
