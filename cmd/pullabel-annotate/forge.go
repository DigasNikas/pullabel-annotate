package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/DigasNikas/pullabel-annotate/internal/config"
	"github.com/DigasNikas/pullabel-annotate/internal/forge"
	"github.com/DigasNikas/pullabel-annotate/internal/manage"
)

// forgeSettings are the options for a connection's settings, except for the
// switch --token-login.
var forgeSettings = []string{"name", "kind", "url", "client-id", "allowed-groups", "admins"}

// forgeCommands are the forge commands, and what each takes. All have --json.
var forgeCommands = map[string]struct {
	slug             bool // which forge it's about
	valued, switches []string
}{
	"list":   {},
	"add":    {slug: true, valued: forgeSettings, switches: []string{"token-login"}},
	"edit":   {slug: true, valued: append([]string{"slug"}, forgeSettings...), switches: []string{"token-login", "yes"}},
	"remove": {slug: true, switches: []string{"yes"}},
	"test":   {slug: true},
	"app":    {valued: []string{"kind", "url"}},
}

// runForge runs one of the forge commands. They use the database the server
// does, while it runs or not. What can't be undone is asked on ask first, and
// answered on in.
func runForge(ctx context.Context, getenv func(string) string, args []string, in io.Reader, ask io.Writer) (answer, error) {
	name := ""
	if len(args) > 0 {
		name = args[0]
	}
	takes, ok := forgeCommands[name]
	if !ok {
		return answer{}, errors.New("forge: say what to do: list, add, edit, remove, test or app")
	}
	opts, words, err := parseArgs(args[1:], takes.valued, append([]string{"json"}, takes.switches...))
	slug := ""
	switch {
	case err != nil:
	case takes.slug && len(words) == 0:
		err = errors.New("which forge? Give its slug, the first part of its address: acme for /acme")
	case takes.slug:
		slug, words = words[0], words[1:]
	}
	if err == nil && len(words) > 0 {
		err = fmt.Errorf("unexpected %q", words[0])
	}
	if err != nil {
		return answer{}, fmt.Errorf("forge %s: %w", name, err)
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		return answer{}, err
	}
	if name == "app" {
		kind, url := strings.ToLower(opts["kind"]), opts["url"]
		if err := forge.CheckKind(kind); err != nil {
			return answer{}, err
		}
		if url != "" {
			if err := forge.CheckURL(url); err != nil {
				return answer{}, err
			}
		}
		app := manage.AppFor(kind, url, cfg.PublicURL)
		return answer{text: app.String(), data: app}, nil
	}

	open := openStore
	if name == "list" || name == "test" {
		open = peekStore
	}
	st, err := open(ctx, cfg)
	if err != nil {
		return answer{}, fmt.Errorf("database: %w", err)
	}
	defer st.Close()
	c := forgeCommand{manage.New(st, cfg.PublicURL), cfg.PublicURL, opts, in, ask}
	switch name {
	case "list":
		return c.list(ctx)
	case "add":
		return c.add(ctx, slug)
	case "edit":
		return c.edit(ctx, slug)
	case "remove":
		return c.remove(ctx, slug)
	}
	results, err := c.m.Test(ctx, slug)
	return report(results), err
}

// forgeCommand is what the commands that use the database work with.
type forgeCommand struct {
	m         *manage.Manager
	publicURL string
	opts      map[string]string
	in        io.Reader
	ask       io.Writer
}

func (c forgeCommand) list(ctx context.Context) (answer, error) {
	forges, err := c.m.List(ctx)
	if err != nil {
		return answer{}, err
	}
	all, texts := []forgeData{}, []string{}
	for _, f := range forges {
		all, texts = append(all, c.data(f)), append(texts, c.text(f))
	}
	if len(forges) == 0 {
		texts = []string{"No forges yet. Add one with: " + commandName() + " forge add\n"}
	}
	return answer{text: strings.Join(texts, "\n"), data: map[string]any{"forges": all}}, nil
}

func (c forgeCommand) add(ctx context.Context, slug string) (answer, error) {
	f, err := c.m.Add(ctx, forge.Conn{
		Slug: slug, Name: c.opts["name"], Kind: c.opts["kind"], URL: c.opts["url"], ClientID: c.opts["client-id"],
		TokenLogin: c.opts["token-login"] == "true", AllowedGroups: split(c.opts["allowed-groups"]), Admins: split(c.opts["admins"]),
	})
	if err != nil {
		return answer{}, err
	}
	return answer{text: fmt.Sprintf("Added. A running server has it within 10 seconds. To see whether it works: %s forge test %s\n\n%s",
		commandName(), f.Slug, c.text(f)), data: c.data(f)}, nil
}

func (c forgeCommand) edit(ctx context.Context, slug string) (answer, error) {
	var ch manage.Changes
	for name, value := range c.opts {
		list := split(value)
		switch name {
		case "kind", "url":
			return answer{}, errors.New("a forge's kind and address can't change: its datasets belong to it. Add another forge instead")
		case "slug":
			ch.Slug = &value
		case "name":
			ch.Name = &value
		case "client-id":
			ch.ClientID = &value
		case "token-login":
			on := value == "true"
			ch.TokenLogin = &on
		case "allowed-groups":
			ch.AllowedGroups = &list
		case "admins":
			ch.Admins = &list
		}
	}
	if ch == (manage.Changes{}) {
		return answer{}, errors.New("forge edit: say what to change: --slug, --name, --client-id, --token-login, --allowed-groups or --admins")
	}
	moves := ch.Slug != nil && *ch.Slug != slug
	if moves && c.opts["yes"] != "true" {
		if _, err := c.m.Preview(ctx, slug, ch); err != nil {
			return answer{}, err
		}
		n, err := c.m.Counts(ctx, slug)
		if err != nil {
			return answer{}, err
		}
		if !c.confirm("yes", "This changes the forge's address from /%s to /%s: old links stop working, and everyone signs in again (it ends %s).\nType yes to go on: ",
			slug, *ch.Slug, count(n.Sessions, "session")) {
			return answer{}, errors.New("nothing changed")
		}
	}
	f, err := c.m.Edit(ctx, slug, ch)
	if err != nil {
		return answer{}, err
	}
	text := "Changed. A running server has it within 10 seconds.\n"
	if !moves && (ch.AllowedGroups != nil || ch.Admins != nil) {
		text += fmt.Sprintf("People who are signed in keep the access they have until they sign in again. To make them: %s sign-out --forge %s --all\n", commandName(), f.Slug)
	}
	return answer{text: text + "\n" + c.text(f), data: c.data(f)}, nil
}

func (c forgeCommand) remove(ctx context.Context, slug string) (answer, error) {
	n, err := c.m.Counts(ctx, slug)
	if err != nil {
		return answer{}, err
	}
	what := fmt.Sprintf("%s, %s and %s", count(n.Datasets, "dataset"), count(n.Answers, "answer"), count(n.Sessions, "session"))
	if c.opts["yes"] != "true" && !c.confirm(slug, "This deletes %s. There's no way back.\nType %s to remove the forge: ", what, slug) {
		return answer{}, errors.New("nothing removed")
	}
	if err := c.m.Remove(ctx, slug); err != nil {
		return answer{}, err
	}
	return answer{text: fmt.Sprintf("Removed %s, with %s.\n", slug, what), data: struct {
		Removed  string `json:"removed"`
		Datasets int    `json:"datasets"`
		Answers  int    `json:"answers"`
		Sessions int    `json:"sessions"`
	}{slug, n.Datasets, n.Answers, n.Sessions}}, nil
}

// confirm asks a question and says whether the person typed want.
func (c forgeCommand) confirm(want, question string, args ...any) bool {
	fmt.Fprintf(c.ask, question, args...)
	line, err := bufio.NewReader(c.in).ReadString('\n')
	if err != nil {
		fmt.Fprintln(c.ask) // nobody pressed Enter
	}
	return strings.TrimSpace(line) == want
}

// forgeData is a connection as --json shows it. Address is where people open it.
type forgeData struct {
	Slug          string   `json:"slug"`
	Name          string   `json:"name"`
	Kind          string   `json:"kind"`
	URL           string   `json:"url"`
	ClientID      string   `json:"client_id"`
	TokenLogin    bool     `json:"token_login"`
	AllowedGroups []string `json:"allowed_groups"`
	Admins        []string `json:"admins"`
	Address       string   `json:"address"`
}

func (c forgeCommand) address(f forge.Conn) string { return c.publicURL + "/" + f.Slug + "/" }

func (c forgeCommand) data(f forge.Conn) forgeData {
	return forgeData{
		Slug: f.Slug, Name: f.Name, Kind: f.Kind, URL: f.URL, ClientID: f.ClientID, TokenLogin: f.TokenLogin,
		// An empty list is [] rather than null.
		AllowedGroups: append([]string{}, f.AllowedGroups...), Admins: append([]string{}, f.Admins...),
		Address: c.address(f),
	}
}

// text is a connection in words, with each setting under the option for it.
func (c forgeCommand) text(f forge.Conn) string {
	var b strings.Builder
	b.WriteString(f.Slug + "\n")
	for _, line := range [][2]string{
		{"name", f.Name}, {"kind", f.Kind}, {"url", f.URL}, {"client-id", f.ClientID}, {"token-login", fmt.Sprint(f.TokenLogin)},
		{"allowed-groups", strings.Join(f.AllowedGroups, ", ")}, {"admins", strings.Join(f.Admins, ", ")}, {"address", c.address(f)},
	} {
		if line[1] == "" {
			line[1] = "(none)"
		}
		fmt.Fprintf(&b, "  %-15s %s\n", line[0], line[1])
	}
	return b.String()
}

// split is a list as an option gives it: with commas.
func split(list string) []string { return strings.Split(list, ",") }
