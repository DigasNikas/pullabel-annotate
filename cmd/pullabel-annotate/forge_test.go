package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/store"
)

// addAcme adds a forge with every setting filled in.
func addAcme(t *testing.T, more ...string) string {
	t.Helper()
	return does(t, append([]string{"forge", "add", "acme", "--name", "Acme GitLab", "--kind", "gitlab", "--url", "https://gitlab.acme.com/",
		"--client-id=app-1", "--allowed-groups", "acme/eng, acme/ops", "--admins", "id:7,uma"}, more...)...)
}

func TestForgeCommands(t *testing.T) {
	settings(t)
	has(t, does(t, "forge", "list"), "No forges yet", "forge add")
	// Adding shows what was stored, so that a group list the shell made something
	// else of is seen.
	has(t, addAcme(t), "Added.", "within 10 seconds", "forge test acme", "allowed-groups  acme/eng, acme/ops\n", "https://pullabel.example.com/acme/\n")
	does(t, "forge", "add", "hub", "--name=GitHub", "--kind=github", "--token-login", "--allowed-groups=*")

	const hub = `
hub
  name            GitHub
  kind            github
  url             https://github.com
  client-id       (none)
  token-login     true
  allowed-groups  *
  admins          (none)
  address         https://pullabel.example.com/hub/
`
	if got, want := does(t, "forge", "list"), `acme
  name            Acme GitLab
  kind            gitlab
  url             https://gitlab.acme.com
  client-id       app-1
  token-login     false
  allowed-groups  acme/eng, acme/ops
  admins          id:7, uma
  address         https://pullabel.example.com/acme/
`+hub; got != want {
		t.Errorf("list =\n%s\nwant\n%s", got, want)
	}

	has(t, does(t, "forge", "edit", "acme", "--name", "Acme", "--token-login=true"), "name            Acme\n", "token-login     true")
	if got, want := does(t, "forge", "list"), `acme
  name            Acme
  kind            gitlab
  url             https://gitlab.acme.com
  client-id       app-1
  token-login     true
  allowed-groups  acme/eng, acme/ops
  admins          id:7, uma
  address         https://pullabel.example.com/acme/
`+hub; got != want {
		t.Errorf("list after an edit =\n%s\nwant\n%s", got, want)
	}

	for _, typed := range []string{"", "\n", "hub\n", "acme2\n", "yes\n"} {
		out, asked, err := pullabel(typed, "forge", "remove", "acme")
		if err == nil || !strings.Contains(err.Error(), "nothing removed") || out != "" {
			t.Errorf("typing %q: err = %v, printed %q", typed, err, out)
		}
		has(t, asked, "This deletes 0 datasets, 0 answers and 0 sessions.", "acme")
		if typed == "" && !strings.HasSuffix(asked, "\n") {
			t.Errorf("what follows the question would be on its line: %q", asked)
		}
	}
	has(t, does(t, "forge", "list"), "acme\n", "hub\n")
	if out, _, err := pullabel("acme\n", "forge", "remove", "acme"); err != nil || !strings.Contains(out, "Removed acme") {
		t.Errorf("typing the slug: %v, printed %q", err, out)
	}
	if got := does(t, "forge", "list"); got != hub[1:] {
		t.Errorf("list after removing =\n%s", got)
	}
}

// Removing says what goes, whether it asks or not.
func TestForgeRemoveCounts(t *testing.T) {
	st := openDB(t, settings(t))
	addAcme(t)
	c, err := st.ForgeBySlug(ctx, "acme")
	must(t, err)
	f := st.Forge(c.ID)
	d, err := f.CreateDataset(ctx, store.Dataset{Name: "risk", OwnerID: 1, SourceProjectIDs: []int64{1}, Keys: []store.Key{{Key: "low"}, {Key: "high"}}})
	must(t, err)
	_, _, err = f.AddItems(ctx, d.ID, []store.Item{{ProjectID: 1, MRIID: 2, MergeSHA: "abcdef1", HeadSHA: "1111111", SampledBy: "random"}})
	must(t, err)
	for rater := range int64(2) {
		must(t, f.SetLabel(ctx, d.ID, 1, 2, rater+1, "low", time.Now()))
	}
	signIn(t, st, "acme", "alice", "bo", "cy")

	_, asked, err := pullabel("no\n", "forge", "remove", "acme")
	if err == nil {
		t.Error("removed without the slug")
	}
	has(t, asked, "This deletes 1 dataset, 2 answers and 3 sessions.")
	has(t, does(t, "forge", "remove", "acme", "--yes"), "acme", "1 dataset, 2 answers and 3 sessions")
	if _, err := st.ForgeBySlug(ctx, "acme"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("after --yes: %v", err)
	}
}

// A new slug is a new address: that's asked first.
func TestForgeEditAsksBeforeMoving(t *testing.T) {
	st := openDB(t, settings(t))
	addAcme(t)
	signIn(t, st, "acme", "alice", "bo")
	for _, typed := range []string{"", "no\n", "acme-eu\n"} {
		out, asked, err := pullabel(typed, "forge", "edit", "acme", "--slug", "acme-eu", "--name", "EU")
		if err == nil || !strings.Contains(err.Error(), "nothing changed") || out != "" {
			t.Errorf("typing %q: err = %v, printed %q", typed, err, out)
		}
		has(t, asked, "/acme", "/acme-eu", "old links", "2 sessions")
	}
	has(t, does(t, "forge", "list"), "acme\n", "Acme GitLab")

	// Everything else, and the slug it has, changes without a question.
	does(t, "forge", "edit", "acme", "--slug", "acme", "--name", "Acme")
	if out, _, err := pullabel("yes\n", "forge", "edit", "acme", "--slug=acme-eu"); err != nil || !strings.Contains(out, "https://pullabel.example.com/acme-eu/") {
		t.Errorf("typing yes: %v, printed %q", err, out)
	}
	has(t, does(t, "forge", "edit", "acme-eu", "--slug=acme", "--yes"), "https://pullabel.example.com/acme/")
	c, err := st.ForgeBySlug(ctx, "acme")
	must(t, err)
	if n, err := st.ForgeCounts(ctx, c.ID); err != nil || n.Sessions != 0 {
		t.Errorf("after moving: %+v, %v", n, err)
	}
	// A forge that isn't there isn't asked about.
	// Nobody is asked about a change that can't be made.
	does(t, "forge", "add", "globex", "--name=Globex", "--kind=gitlab", "--url=https://gitlab.globex.example", "--token-login", "--allowed-groups=*")
	for _, c := range []struct{ change, says string }{
		{"--slug=Acme_EU", "slug"}, {"--slug=api", "slug"}, {"--slug=globex", `there's already a forge "globex"`}, {"--slug=acme-eu --name=", "name"},
	} {
		_, asked, err := pullabel("yes\n", append([]string{"forge", "edit", "acme"}, strings.Fields(c.change)...)...)
		if err == nil || !strings.Contains(err.Error(), c.says) || asked != "" {
			t.Errorf("%s: asked %q, then %v, want an error about %s", c.change, asked, err, c.says)
		}
	}
	if _, asked, err := pullabel("yes\n", "forge", "edit", "nobody", "--slug", "x1"); err == nil || asked != "" {
		t.Errorf("a forge that isn't there: err = %v, asked %q", err, asked)
	}
}

// Who may sign in, and who the admins are, is read at sign-in. Someone who
// takes it away has to know that it isn't at once.
func TestForgeEditSaysWhoKeepsAccess(t *testing.T) {
	settings(t)
	addAcme(t)
	const hint = "sign-out --forge acme --all"
	for _, option := range []string{"--allowed-groups=acme", "--admins=id:8"} {
		has(t, does(t, "forge", "edit", "acme", option), hint)
	}
	if out := does(t, "forge", "edit", "acme", "--name=Acme"); strings.Contains(out, hint) {
		t.Errorf("a new name ends nobody's access:\n%s", out)
	}
	if out := does(t, "forge", "edit", "acme", "--slug=new", "--yes", "--admins="); strings.Contains(out, "sign-out") {
		t.Errorf("a new slug signs everyone out already:\n%s", out)
	}
}

// Changing one setting from the command line leaves the others.
func TestEditLeavesTheRest(t *testing.T) {
	st := openDB(t, settings(t))
	addAcme(t, "--token-login")
	before, err := st.ForgeBySlug(ctx, "acme")
	must(t, err)
	check := func(what string) {
		t.Helper()
		if after, err := st.ForgeBySlug(ctx, "acme"); err != nil || !reflect.DeepEqual(after, before) {
			t.Errorf("%s: %+v, %v; want %+v", what, after, err, before)
		}
	}
	does(t, "forge", "edit", "acme", "--name=Other")
	before.Name = "Other"
	check("the name")
	does(t, "forge", "edit", "acme", "--client-id=")
	before.ClientID = ""
	check("no app")
	before.ClientID, before.TokenLogin, before.AllowedGroups, before.Admins = "app-2", false, []string{"a", "b"}, []string{}
	does(t, "forge", "edit", "acme", "--client-id=app-2", "--token-login=false", "--allowed-groups=a,b", "--admins=")
	check("several at once")
}

func TestForgeArguments(t *testing.T) {
	dsn := settings(t)
	addAcme(t)
	const stays = "a forge's kind and address can't change: its datasets belong to it. Add another forge instead"
	for _, tc := range []struct{ args, want string }{
		{"forge", "list, add, edit, remove, test or app"},
		{"forge show", "list, add, edit, remove, test or app"},
		{"forge list acme", `forge list: unexpected "acme"`},
		{"forge add", "forge add: which forge? Give its slug"},
		{"forge add one two --name x", `forge add: unexpected "two"`},
		{"forge add new --colour blue", `forge add: unknown option "--colour"`},
		{"forge add new --name x --kind gitlab --url https://x.example.com --client-id a", "--allowed-groups is required"},
		{"forge add acme --name x --kind github --client-id a --allowed-groups *", `there's already a forge "acme"`},
		{"forge edit acme", "forge edit: say what to change"},
		{"forge edit acme --yes", "forge edit: say what to change"},
		{"forge edit acme --kind github", stays},
		{"forge edit acme --url=https://gitlab.com --name x", stays},
		{"forge edit nobody --name x", `there's no forge "nobody"`},
		{"forge remove nobody --yes", `there's no forge "nobody"`},
		{"forge remove", "forge remove: which forge? Give its slug"},
		{"forge test nobody", `there's no forge "nobody"`},
		{"forge app", "--kind must be"},
		{"forge app --kind bitbucket", "--kind must be"},
		{"forge app --kind gitlab --url gitlab.acme.com", "--url must be"},
	} {
		fails(t, tc.want, strings.Fields(tc.args)...)
	}
	c, err := openDB(t, dsn).ForgeBySlug(ctx, "acme")
	if err != nil || c.Name != "Acme GitLab" || c.Kind != "gitlab" || c.URL != "https://gitlab.acme.com" {
		t.Errorf("after what's refused: %+v, %v", c, err)
	}
	t.Setenv("SESSION_TTL", "soon")
	fails(t, "SESSION_TTL", "forge", "list")
}

// The command and the admin page add the same forges, and refuse the same ones
// in the same words. TestPageAddsWhatTheCommandDoes has the other half.
func TestCommandAddsWhatThePageDoes(t *testing.T) {
	file, err := os.ReadFile("../../internal/manage/testdata/forges.json")
	must(t, err)
	var cases []struct {
		What, Refused string
		Forge         forge.Conn
		Stored        *forge.Conn // if it isn't as it was given
	}
	must(t, json.Unmarshal(file, &cases))
	for _, tc := range cases {
		t.Run(tc.What, func(t *testing.T) {
			st := openDB(t, settings(t))
			does(t, "forge", "add", "taken", "--name=Taken", "--kind=github", "--token-login", "--allowed-groups=*")
			f := tc.Forge
			_, _, err := pullabel("", "forge", "add", f.Slug, "--name="+f.Name, "--kind="+f.Kind, "--url="+f.URL, "--client-id="+f.ClientID,
				fmt.Sprintf("--token-login=%v", f.TokenLogin), "--allowed-groups="+strings.Join(f.AllowedGroups, ","), "--admins="+strings.Join(f.Admins, ","))
			forges, listErr := st.Forges(ctx)
			must(t, listErr)
			if tc.Refused != "" {
				if err == nil || err.Error() != tc.Refused || len(forges) != 1 {
					t.Errorf("err = %v, want %s; stored %+v", err, tc.Refused, forges)
				}
				return
			}
			want := tc.Stored
			if want == nil {
				want = &tc.Forge
			}
			got, findErr := st.ForgeBySlug(ctx, want.Slug)
			got.ID = ""
			if err != nil || findErr != nil || !reflect.DeepEqual(got, *want) {
				t.Errorf("err = %v, %v; stored %+v, want %+v", err, findErr, got, *want)
			}
		})
	}
}

// Looking at the forges doesn't make a database, nor a directory for one.
func TestForgeListMakesNothing(t *testing.T) {
	settings(t)
	t.Setenv("DATABASE_URL", "")
	t.Setenv("PULLABEL_DATA", "data")
	has(t, does(t, "forge", "list"), "No forges yet")
	fails(t, `there's no forge "acme"`, "forge", "test", "acme")
	if got := files(t, "."); len(got) != 0 {
		t.Errorf("files after = %v", got)
	}
	addAcme(t) // the first one does
	if got := files(t, "data"); !reflect.DeepEqual(got, []string{"pullabel.db"}) {
		t.Errorf("files after adding = %v, want the database", got)
	}
}

func TestForgeTest(t *testing.T) {
	settings(t)
	url := fakeGitLab(t, "app-1").URL
	does(t, "forge", "add", "acme", "--name=Acme", "--kind=gitlab", "--url="+url, "--client-id=app-1", "--allowed-groups=*")
	does(t, "forge", "add", "wrong", "--name=Wrong", "--kind=gitlab", "--url="+url, "--client-id=app-2", "--allowed-groups=*")
	if got, want := does(t, "forge", "test", "acme"), "ok   forge: "+url+"/api/v4 answers\nok   app: the forge knows client ID app-1\n"; got != want {
		t.Errorf("test =\n%s\nwant\n%s", got, want)
	}
	out, _, err := pullabel("", "forge", "test", "wrong")
	if !errors.Is(err, errReported) {
		t.Errorf("an unknown app: err = %v, want the command to fail", err)
	}
	has(t, out, "ok   forge:", "fail app:", "app-2")
}

func TestForgeApp(t *testing.T) {
	settings(t)
	has(t, does(t, "forge", "app", "--kind", "gitlab", "--url", "https://gitlab.acme.com"),
		"Create an OAuth application at https://gitlab.acme.com/-/user_settings/applications with:\n",
		"  Redirect URI: https://pullabel.example.com/callback\n", "--client-id")
	has(t, does(t, "forge", "app", "--kind=GitHub"), "https://github.com/settings/apps/new", "Enable Device Flow: ticked")
	has(t, does(t, "forge", "app", "--kind=forgejo"), "Forgejo needs no app", "--token-login")
	// On this machine only, the port is the one it listens on.
	t.Setenv("PUBLIC_URL", "")
	t.Setenv("LISTEN_ADDR", "127.0.0.1:9000")
	has(t, does(t, "forge", "app", "--kind", "gitea"), "https://gitea.com/", "http://localhost:9000/callback")
}

// data runs a command with --json and returns what it prints, decoded.
func data(t *testing.T, typed string, args ...string) (map[string]any, error) {
	t.Helper()
	out, _, err := pullabel(typed, append(args, "--json")...)
	var got map[string]any
	if jsonErr := json.Unmarshal([]byte(out), &got); jsonErr != nil {
		t.Fatalf("%v: not JSON: %v\n%s", args, jsonErr, out)
	}
	return got, err
}

func TestForgeJSON(t *testing.T) {
	st := openDB(t, settings(t))
	url := fakeGitLab(t, "app-1").URL
	acme := map[string]any{
		"slug": "acme", "name": "Acme & co", "kind": "gitlab", "url": url, "client_id": "app-1", "token_login": false,
		"allowed_groups": []any{"acme"}, "admins": []any{}, "address": "https://pullabel.example.com/acme/",
	}
	edited := map[string]any{}
	for k, v := range acme {
		edited[k] = v
	}
	edited["admins"], edited["allowed_groups"] = []any{"id:7"}, []any{"acme", "ops"}
	for _, tc := range []struct {
		typed string
		args  []string
		want  map[string]any
	}{
		{"", []string{"forge", "list"}, map[string]any{"forges": []any{}}},
		{"", []string{"forge", "add", "acme", "--name=Acme & co", "--kind=gitlab", "--url=" + url, "--client-id=app-1", "--allowed-groups=acme"}, acme},
		{"", []string{"forge", "list"}, map[string]any{"forges": []any{acme}}},
		{"", []string{"forge", "edit", "acme", "--admins=id:7", "--allowed-groups=acme,ops"}, edited},
		{"", []string{"forge", "edit", "acme", "--admins="}, map[string]any{
			"slug": "acme", "name": "Acme & co", "kind": "gitlab", "url": url, "client_id": "app-1", "token_login": false,
			"allowed_groups": []any{"acme", "ops"}, "admins": []any{}, "address": "https://pullabel.example.com/acme/",
		}},
		{"", []string{"forge", "test", "acme"}, map[string]any{"ok": true, "checks": []any{
			map[string]any{"name": "forge", "status": "ok", "detail": url + "/api/v4 answers"},
			map[string]any{"name": "app", "status": "ok", "detail": "the forge knows client ID app-1"},
		}}},
		{"", []string{"sign-out", "--all"}, map[string]any{"signed_out": []any{}}},
		{"acme\n", []string{"forge", "remove", "acme"}, map[string]any{"removed": "acme", "datasets": 0.0, "answers": 0.0, "sessions": 2.0}},
	} {
		if tc.typed != "" {
			signIn(t, st, "acme", "alice", "bo")
		}
		got, err := data(t, tc.typed, tc.args...)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%v: err = %v, got\n%v\nwant\n%v", tc.args, err, got, tc.want)
		}
	}
	addAcme(t, "--name=R&D <eu>")
	has(t, does(t, "forge", "list", "--json"), `"name": "R&D <eu>"`) // for people to read, too
	got, err := data(t, "", "forge", "app", "--kind", "gitlab")
	if err != nil || got["kind"] != "gitlab" || got["app"] != "an OAuth application" || got["page"] == "" || len(got["fields"].([]any)) != 4 {
		t.Errorf("app: %v, %v", got, err)
	}
}

// A command that fails says so as data too, whatever's wrong.
func TestForgeJSONWhenItFails(t *testing.T) {
	settings(t)
	addAcme(t)
	failed := func(typed, want string, args ...string) {
		t.Helper()
		got, err := data(t, typed, args...)
		said, _ := got["error"].(string)
		if !errors.Is(err, errReported) || len(got) != 1 || !strings.Contains(said, want) || strings.Contains(said, "Usage:") {
			t.Errorf("%v: err = %v, got %v; want only an error with %q", args, err, got, want)
		}
	}
	failed("", "list, add, edit", "forge")
	if out := does(t, "forge", "list", "--json=true"); !strings.HasPrefix(out, "{") {
		t.Errorf("--json=true printed %q", out)
	}
	if out := does(t, "forge", "list", "--json=false"); strings.HasPrefix(out, "{") {
		t.Errorf("--json=false printed %q", out)
	}
	failed("", "which forge?", "forge", "add")
	failed("", "--name is required", "forge", "add", "new")
	failed("", "no forge", "forge", "edit", "nobody", "--name=x")
	failed("no\n", "nothing changed", "forge", "edit", "acme", "--slug=new")
	failed("no\n", "nothing removed", "forge", "remove", "acme")
	failed("", "no forge", "forge", "test", "nobody")
	failed("", "--kind", "forge", "app")
	failed("", "--all", "sign-out")
	t.Setenv("SESSION_TTL", "soon")
	failed("", "SESSION_TTL", "forge", "list")
	failed("", "SESSION_TTL", "sign-out", "--all")
}
