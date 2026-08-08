package model

import "sort"

// SortPRs orders PRs within a category by GitHub-status urgency, then by most
// recently updated. Lower rank sorts first.
func SortPRs(prs []PullRequest) {
	sort.SliceStable(prs, func(i, j int) bool {
		ri, rj := statusRank(prs[i]), statusRank(prs[j])
		if ri != rj {
			return ri < rj
		}
		return prs[i].UpdatedAt.After(prs[j].UpdatedAt)
	})
}

// statusRank maps a PR's derived badge to a sort priority:
//
//	0 CI failing
//	1 changes requested / conflict
//	2 waiting on review
//	3 CI running / pending
//	4 green / blocked (approved)
//	5 draft
func statusRank(p PullRequest) int {
	switch p.Badge() {
	case BadgeCIFail:
		return 0
	case BadgeConflict, BadgeChanges:
		return 1
	case BadgeReview:
		return 2
	case BadgeRunning, BadgePending:
		return 3
	case BadgeGreen, BadgeBlocked, BadgeUnknown:
		return 4
	case BadgeDraft:
		return 5
	default:
		return 4
	}
}
