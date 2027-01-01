package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseArgs(t *testing.T) {
	valued, switches := []string{"name", "url"}, []string{"yes", "token-login"}
	for _, tc := range []struct {
		args  string
		opts  map[string]string
		words []string
	}{
		{"", map[string]string{}, nil},
		{"acme --name x", map[string]string{"name": "x"}, []string{"acme"}},
		{"--name x acme --yes zeta", map[string]string{"name": "x", "yes": "true"}, []string{"acme", "zeta"}},
		{"--name=x=y --url=", map[string]string{"name": "x=y", "url": ""}, nil},
		{"--name= --token-login=false", map[string]string{"name": "", "token-login": "false"}, nil},
		{"--token-login=true --name=--yes", map[string]string{"token-login": "true", "name": "--yes"}, nil},
		{"--name x --name y", map[string]string{"name": "y"}, nil},
	} {
		opts, words, err := parseArgs(strings.Fields(tc.args), valued, switches)
		if err != nil || !reflect.DeepEqual(opts, tc.opts) || !reflect.DeepEqual(words, tc.words) {
			t.Errorf("%q = %v, %v, %v; want %v, %v", tc.args, opts, words, err, tc.opts, tc.words)
		}
	}
	// A value is taken as it is, trimmed.
	if opts, _, err := parseArgs([]string{"--name", " Acme GitLab "}, valued, nil); err != nil || opts["name"] != "Acme GitLab" {
		t.Errorf("a name with spaces: %v, %v", opts, err)
	}
	for args, want := range map[string]string{
		"--colour blue":     `unknown option "--colour"`,
		"-v":                `unknown option "-v"`,
		"-name x":           `unknown option "-name"`,
		"--name":            "--name needs a value",
		"--name --yes":      "--name needs a value",
		"--yes=maybe":       "--yes must be true or false",
		"--token-login=":    "--token-login must be true or false",
		"--nameless=x":      `unknown option "--nameless"`,
		"--json":            `unknown option "--json"`, // unless it's one of them
		"--":                `unknown option "--"`,
		"acme --url x -yes": `unknown option "-yes"`,
	} {
		if _, _, err := parseArgs(strings.Fields(args), valued, switches); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want %q", args, err, want)
		}
	}
}
