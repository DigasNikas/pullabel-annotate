package auth

import "strings"

// GroupMatches reports whether a user in userGroups belongs to target:
// the same group, a subgroup of it, or an ancestor (GitLab members of an
// ancestor group inherit membership).
func GroupMatches(userGroups []string, target string) bool {
	for _, u := range userGroups {
		if u == target || strings.HasPrefix(u, target+"/") || strings.HasPrefix(target, u+"/") {
			return true
		}
	}
	return false
}
