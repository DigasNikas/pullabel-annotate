package auth

import "strings"

// GroupMatches reports whether a user in userGroups belongs to target: the
// same group, or a subgroup of it. With inherit (GitLab), members of an
// ancestor group also belong to its subgroups. Without it (GitHub, where a
// group is an organization or organization/team), an organization member is
// not on every team. Paths are case-insensitive, and stray leading or
// trailing slashes in configuration are ignored.
func GroupMatches(userGroups []string, target string, inherit bool) bool {
	target = normGroup(target)
	for _, u := range userGroups {
		u = normGroup(u)
		if u == target || strings.HasPrefix(u, target+"/") || (inherit && strings.HasPrefix(target, u+"/")) {
			return true
		}
	}
	return false
}

func normGroup(p string) string { return strings.ToLower(strings.Trim(strings.TrimSpace(p), "/")) }
