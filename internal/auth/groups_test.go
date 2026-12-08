package auth

import "testing"

func TestGroupMatches(t *testing.T) {
	cases := []struct {
		user   []string
		target string
		want   bool
	}{
		{[]string{"acme/eng"}, "acme/eng", true},
		{[]string{"acme/eng/sre"}, "acme/eng", true},
		{[]string{"acme"}, "acme/eng", true},
		{[]string{"acme/engineering-old"}, "acme/eng", false},
		{[]string{"acme/eng"}, "acme/engineering", false},
		{nil, "acme", false},
		{[]string{"other", "acme/eng"}, "acme/eng", true},
		{[]string{"Acme-Corp/Eng"}, "acme-corp/eng", true},
		{[]string{"acme-corp/eng/sre"}, "Acme-Corp/Eng/", true},
		{[]string{"acme/eng"}, "/acme/eng", true},
	}
	for _, c := range cases {
		if got := GroupMatches(c.user, c.target, true); got != c.want {
			t.Errorf("GroupMatches(%q, %q) = %v, want %v", c.user, c.target, got, c.want)
		}
	}
}

// On GitHub an organization member isn't on every team, but a team member is
// in the organization.
func TestGroupMatchesWithoutInheritance(t *testing.T) {
	cases := []struct {
		user   []string
		target string
		want   bool
	}{
		{[]string{"acme"}, "acme/platform", false},
		{[]string{"acme", "acme/platform"}, "acme/platform", true},
		{[]string{"acme/platform"}, "acme", true},
		{[]string{"Acme"}, "acme", true},
	}
	for _, c := range cases {
		if got := GroupMatches(c.user, c.target, false); got != c.want {
			t.Errorf("GroupMatches(%q, %q) = %v, want %v", c.user, c.target, got, c.want)
		}
	}
}
