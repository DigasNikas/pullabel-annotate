package auth

import "strings"

// GroupMatches reports whether a user in userGroups belongs to target:
// the same group, a subgroup of it, or an ancestor (GitLab members of an
// ancestor group inherit membership). GitLab paths are case-insensitive, and
// stray leading or trailing slashes in configuration are ignored.
func GroupMatches(userGroups []string, target string) bool {
	target = normGroup(target)
	for _, u := range userGroups {
		u = normGroup(u)
		if u == target || strings.HasPrefix(u, target+"/") || strings.HasPrefix(target, u+"/") {
			return true
		}
	}
	return false
}

func normGroup(p string) string { return strings.ToLower(strings.Trim(strings.TrimSpace(p), "/")) }
