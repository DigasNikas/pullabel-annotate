package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/DigasNikas/pullabel-annotate/internal/manage"
)

// parseArgs splits a command's arguments into its options, by name, and the
// other words. Each of valued takes a value: --name x or --name=x. Each of
// switches is true when it's there, or as it says: --yes or --yes=false.
func parseArgs(args, valued, switches []string) (opts map[string]string, words []string, err error) {
	opts = map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			words = append(words, a)
			continue
		}
		option, value, hasValue := strings.Cut(a, "=")
		name := strings.TrimPrefix(option, "--")
		switch {
		case option == "--"+name && slices.Contains(switches, name):
			if !hasValue {
				value = "true"
			}
			if value != "true" && value != "false" {
				return nil, nil, fmt.Errorf("%s must be true or false, got %q", option, value)
			}
		case option == "--"+name && slices.Contains(valued, name):
			if !hasValue {
				if i++; i == len(args) || strings.HasPrefix(args[i], "--") {
					return nil, nil, fmt.Errorf("%s needs a value", option)
				}
				value = args[i]
			}
		default:
			return nil, nil, fmt.Errorf("unknown option %q", option)
		}
		opts[name] = strings.TrimSpace(value)
	}
	return opts, words, nil
}

// answer is what a command has to say, in words and as data.
type answer struct {
	text   string
	data   any
	failed bool // it did what was asked, and the news is bad
}

// errReported makes Pullabel exit with a failure and nothing more to say.
var errReported = errors.New("the command failed, and has said why")

// reply prints a command's answer. With --json among its arguments that's data,
// also when the command fails: {"error": "…"}.
func reply(out io.Writer, args []string, a answer, err error) error {
	if !slices.Contains(args, "--json") && !slices.Contains(args, "--json=true") {
		if err != nil {
			return err
		}
		io.WriteString(out, a.text)
	} else {
		if err != nil {
			a.data = map[string]string{"error": err.Error()}
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		enc.Encode(a.data)
	}
	if err != nil || a.failed {
		return errReported
	}
	return nil
}

// report is the answer of a command that checks things: a line for each. It's
// bad news if one failed.
func report(results []manage.Result) answer {
	var b strings.Builder
	failed := false
	for _, r := range results {
		fmt.Fprintf(&b, "%-4s %s: %s\n", r.Status, r.Name, r.Detail)
		failed = failed || r.Status == "fail"
	}
	return answer{b.String(), struct {
		OK     bool            `json:"ok"`
		Checks []manage.Result `json:"checks"`
	}{!failed, results}, failed}
}

// count is a number of things, such as "1 session" or "3 sessions".
func count(n int, thing string) string {
	if n != 1 {
		thing += "s"
	}
	return fmt.Sprintf("%d %s", n, thing)
}
