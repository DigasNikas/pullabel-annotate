package store

import (
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DigasNikas/pullabel-annotate/internal/forge"
)

func TestForgesRoundTrip(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		acme, err := s.AddForge(ctx, forge.Conn{
			Slug: "acme", Name: "alpha", Kind: "gitlab", URL: "https://gitlab.example.com", ClientID: "client-1",
			TokenLogin: true, AllowedGroups: []string{"acme/eng", "acme/ops"}, Admins: []string{"id:1234", "rita"},
		})
		must(t, err)
		if len(acme.ID) != 32 {
			t.Errorf("id = %q", acme.ID)
		}
		got, err := s.ForgeBySlug(ctx, "acme")
		must(t, err)
		if !reflect.DeepEqual(got, acme) {
			t.Errorf("read back %+v, want %+v", got, acme)
		}
		if got.Name != "alpha" || got.Kind != "gitlab" || got.URL != "https://gitlab.example.com" || got.ClientID != "client-1" || !got.TokenLogin ||
			!reflect.DeepEqual(got.AllowedGroups, []string{"acme/eng", "acme/ops"}) || !reflect.DeepEqual(got.Admins, []string{"id:1234", "rita"}) {
			t.Errorf("fields = %+v", got)
		}
		if _, err := s.ForgeBySlug(ctx, "nope"); !errors.Is(err, ErrNotFound) {
			t.Errorf("unknown slug: %v", err)
		}

		if _, err := s.AddForge(ctx, forge.Conn{Slug: "acme", Name: "other", Kind: "github", URL: "https://github.com"}); !errors.Is(err, ErrConflict) {
			t.Errorf("the same slug twice: %v, want ErrConflict", err)
		}
		gamma, err := s.AddForge(ctx, forge.Conn{Slug: "aaa", Name: "gamma", Kind: "github", URL: "https://github.com"})
		must(t, err)
		_, err = s.AddForge(ctx, forge.Conn{Slug: "zzz", Name: "Beta", Kind: "gitea", URL: "https://gitea.example.com"})
		must(t, err)

		// By name, whatever the case.
		all, err := s.Forges(ctx)
		must(t, err)
		var names []string
		for _, c := range all {
			names = append(names, c.Name)
		}
		if !reflect.DeepEqual(names, []string{"alpha", "Beta", "gamma"}) {
			t.Errorf("names = %v", names)
		}

		change := acme
		change.Slug, change.Name, change.ClientID, change.TokenLogin = "acme-2", "renamed", "client-2", false
		change.AllowedGroups, change.Admins = []string{"*"}, nil
		// A forge's datasets belong to it, so it can't become another one.
		change.Kind, change.URL = "github", "https://github.com"
		must(t, s.UpdateForge(ctx, change))
		got, err = s.ForgeBySlug(ctx, "acme-2")
		must(t, err)
		if got.ID != acme.ID || got.Name != "renamed" || got.ClientID != "client-2" || got.TokenLogin ||
			!got.AllowsEveryone() || len(got.Admins) != 0 {
			t.Errorf("after the update: %+v", got)
		}
		if got.Kind != "gitlab" || got.URL != "https://gitlab.example.com" {
			t.Errorf("the update changed the kind or URL: %+v", got)
		}
		if _, err := s.ForgeBySlug(ctx, "acme"); !errors.Is(err, ErrNotFound) {
			t.Errorf("the old slug: %v", err)
		}
		change.Slug = gamma.Slug
		if err := s.UpdateForge(ctx, change); !errors.Is(err, ErrConflict) {
			t.Errorf("changing to a slug that's taken: %v, want ErrConflict", err)
		}
		change.ID, change.Slug = newID(), "delta"
		if err := s.UpdateForge(ctx, change); !errors.Is(err, ErrNotFound) {
			t.Errorf("updating a forge that isn't there: %v, want ErrNotFound", err)
		}
	})
}

// A forge's slug is part of its address and its cookies, so a new one signs
// everyone on it out. Nothing else does.
func TestNewSlugEndsTheForgesSessions(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		acme, other := addForge(t, s), addForge(t, s)
		signedIn := func(c forge.Conn) bool {
			_, err := s.Forge(c.ID).GetSession(ctx, "cookie", t0)
			if err != nil && !errors.Is(err, ErrNotFound) {
				t.Fatal(err)
			}
			return err == nil
		}
		for _, c := range []forge.Conn{acme, other} {
			must(t, s.Forge(c.ID).CreateSession(ctx, Session{ID: "cookie", UserID: 1, ExpiresAt: t0.Add(time.Hour)}))
		}
		acme.Name, acme.AllowedGroups = "renamed", []string{"acme/eng"}
		must(t, s.UpdateForge(ctx, acme))
		if !signedIn(acme) {
			t.Error("a new name ended the forge's sessions")
		}
		acme.Slug = other.Slug
		if err := s.UpdateForge(ctx, acme); !errors.Is(err, ErrConflict) {
			t.Fatalf("taken slug: %v", err)
		}
		if !signedIn(acme) {
			t.Error("an update that was refused ended the forge's sessions")
		}
		acme.Slug = "renamed"
		must(t, s.UpdateForge(ctx, acme))
		if signedIn(acme) {
			t.Error("a new slug left the forge's sessions")
		}
		if !signedIn(other) {
			t.Error("a new slug ended another forge's sessions")
		}
	})
}

// Every method of one forge's store, called with the ID of another forge's
// dataset or session. None finds it, and none changes it.
func TestForgesShareNothing(t *testing.T) {
	notFound := func(t *testing.T, err error) {
		t.Helper()
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
	}
	empty := func(t *testing.T, found any, err error) {
		t.Helper()
		if v := reflect.ValueOf(found); err != nil || v.Len() != 0 {
			t.Errorf("found %+v, %v, want nothing", found, err)
		}
	}
	// own is a's dataset and theirs is the other forge's. cookie is the other
	// forge's session.
	type call func(t *testing.T, a *ForgeStore, own, theirs Dataset, cookie string)
	calls := map[string]call{
		"CreateDataset": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			d, err := a.CreateDataset(ctx, theirs)
			if must(t, err); d.ID == theirs.ID {
				t.Error("the new dataset took the other one's ID")
			}
		},
		"GetDataset": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			_, err := a.GetDataset(ctx, theirs.ID)
			notFound(t, err)
		},
		"ListDatasets": func(t *testing.T, a *ForgeStore, own, _ Dataset, _ string) {
			all, err := a.ListDatasets(ctx)
			if must(t, err); len(all) != 1 || all[0].ID != own.ID || len(all[0].Keys) != 2 || len(all[0].Members) != 1 {
				t.Errorf("list = %+v, want only %s", all, own.ID)
			}
		},
		"UpdateDataset": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			theirs.Name, theirs.Members = "taken over", nil
			notFound(t, a.UpdateDataset(ctx, theirs, Event{Kind: "renamed"}))
		},
		"DeleteDataset": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			notFound(t, a.DeleteDataset(ctx, theirs.ID))
		},
		"AddKey": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			notFound(t, a.AddKey(ctx, theirs.ID, "new", Event{Kind: "label_added"}))
		},
		"SetKeyRetired": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			notFound(t, a.SetKeyRetired(ctx, theirs.ID, "high", true, Event{Kind: "label_retired"}))
		},
		"DeleteKey": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			notFound(t, a.DeleteKey(ctx, theirs.ID, "high", Event{Kind: "label_deleted"})) // unused
			notFound(t, a.DeleteKey(ctx, theirs.ID, "low", Event{Kind: "label_deleted"}))  // used: not even that is said
		},
		"AddItems": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			_, _, err := a.AddItems(ctx, theirs.ID, []Item{item(1), item(3)}, Event{Kind: "mrs_added"})
			notFound(t, err)
		},
		"ItemKeys": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			found, err := a.ItemKeys(ctx, theirs.ID)
			empty(t, found, err)
		},
		"Queue": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			found, err := a.Queue(ctx, theirs.ID, 9, 20) // a rater who hasn't answered anything
			empty(t, found, err)
		},
		"SetLabel": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			notFound(t, a.SetLabel(ctx, theirs.ID, 42, 1, 7, "high", t0.Add(time.Minute)))
		},
		"Skip": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			notFound(t, a.Skip(ctx, theirs.ID, 42, 1, 7, t0.Add(time.Minute), ""))
		},
		"DeleteLabel": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			must(t, a.DeleteLabel(ctx, theirs.ID, 42, 1, 7))
		},
		"DeleteSkip": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			must(t, a.DeleteSkip(ctx, theirs.ID, 42, 2, 7))
		},
		"Answers": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			found, err := a.Answers(ctx, theirs.ID, 7)
			empty(t, found, err)
		},
		"Progress": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			if p, err := a.Progress(ctx, theirs.ID, 7); err != nil || p != (Progress{}) {
				t.Errorf("progress = %+v, %v, want none", p, err)
			}
		},
		"ProgressAll": func(t *testing.T, a *ForgeStore, own, _ Dataset, _ string) {
			all, err := a.ProgressAll(ctx, 7)
			if must(t, err); len(all) != 1 || all[own.ID] != (Progress{Items: 2, Mine: 1, Raters: 1}) {
				t.Errorf("progress = %+v, want only %s's", all, own.ID)
			}
		},
		"Report": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			r, err := a.Report(ctx, theirs.ID)
			if must(t, err); r.Items != 0 || len(r.MRs) != 0 || len(r.Raters) != 0 {
				t.Errorf("report = %+v, want nothing", r)
			}
		},
		"ExportRows": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			must(t, a.ExportRows(ctx, theirs.ID, func(r ExportRow) error {
				t.Errorf("row = %+v, want none", r)
				return nil
			}))
		},
		"ListEvents": func(t *testing.T, a *ForgeStore, _, theirs Dataset, _ string) {
			found, err := a.ListEvents(ctx, theirs.ID)
			empty(t, found, err)
		},
		"CreateSession": func(t *testing.T, a *ForgeStore, _, _ Dataset, cookie string) {
			must(t, a.CreateSession(ctx, Session{ID: cookie, UserID: 8, Username: "bo", ExpiresAt: t0.Add(time.Hour)}))
		},
		"GetSession": func(t *testing.T, a *ForgeStore, _, _ Dataset, cookie string) {
			_, err := a.GetSession(ctx, cookie, t0)
			notFound(t, err)
			_, err = a.GetSession(ctx, cookie, t0.Add(2*time.Hour)) // expired ones are deleted when read
			notFound(t, err)
		},
		"DeleteSession": func(t *testing.T, a *ForgeStore, _, _ Dataset, cookie string) {
			must(t, a.DeleteSession(ctx, cookie))
		},
		"DeleteUserSessions": func(t *testing.T, a *ForgeStore, _, _ Dataset, _ string) {
			if n, err := a.DeleteUserSessions(ctx, "alice"); err != nil || n != 1 {
				t.Errorf("ended %d, %v, want its own one", n, err)
			}
		},
		"DeleteAllSessions": func(t *testing.T, a *ForgeStore, _, _ Dataset, _ string) {
			if n, err := a.DeleteAllSessions(ctx); err != nil || n != 1 {
				t.Errorf("ended %d, %v, want its own one", n, err)
			}
		},
		"Ping": func(t *testing.T, a *ForgeStore, _, _ Dataset, _ string) { must(t, a.Ping(ctx)) },
	}

	methods := reflect.TypeFor[*ForgeStore]()
	if methods.NumMethod() != len(calls) {
		t.Errorf("%d methods and %d entries", methods.NumMethod(), len(calls))
	}
	eachStore(t, func(t *testing.T, s *Store) {
		for i := range methods.NumMethod() {
			name := methods.Method(i).Name
			t.Run(name, func(t *testing.T) {
				call, ok := calls[name]
				if !ok {
					t.Fatal("this method has no entry in the test")
				}
				a, b := seedForge(t, s), seedForge(t, s)
				own, theirs := seedEverything(t, a), seedEverything(t, b)
				before := rowsOf(t, s, b.id)
				call(t, a, own, theirs, sessionOf(b))
				if after := rowsOf(t, s, b.id); !reflect.DeepEqual(after, before) {
					t.Errorf("the other forge's rows changed\nbefore: %v\nafter:  %v", before, after)
				}
			})
		}
	})
}

// Dataset IDs are random, so two forges never have the same one. If they did,
// say after a dataset was copied by hand, they'd still share nothing: every
// query looks at the forge as well.
func TestSameIDsOnTwoForges(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		a, b := seedForge(t, s), seedForge(t, s)
		d := seedEverything(t, b)
		copyRows(t, s, b.id, a.id)
		// b moves on: new labels, one retired, an MR, answers and history.
		must(t, b.AddKey(ctx, d.ID, "new", Event{At: t0, By: rita, Kind: "label_added"}))
		must(t, b.AddKey(ctx, d.ID, "newer", Event{At: t0, By: rita, Kind: "label_added"}))
		_, _, err := b.AddItems(ctx, d.ID, []Item{item(3), item(4)}, Event{At: t0, By: rita, Kind: "mrs_added"})
		must(t, err)
		must(t, b.SetLabel(ctx, d.ID, 42, 1, 8, "high", t0))
		must(t, b.SetLabel(ctx, d.ID, 42, 2, 8, "new", t0))
		must(t, b.SetKeyRetired(ctx, d.ID, "low", true))
		before := rowsOf(t, s, b.id)

		// None of that shows on a.
		got, err := a.GetDataset(ctx, d.ID)
		must(t, err)
		if !reflect.DeepEqual(got.Keys, []Key{{Key: "low"}, {Key: "high"}}) || len(got.Members) != 1 {
			t.Errorf("dataset = %+v", got)
		}
		if q, err := a.Queue(ctx, d.ID, 9, 20); err != nil || !eq(iids(q), []int64{2, 1}) {
			t.Errorf("queue = %v, %v, want MR 2, then 1, which has a label", iids(q), err)
		}
		if all, err := a.ProgressAll(ctx, 7); err != nil || len(all) != 1 || all[d.ID] != (Progress{Items: 2, Mine: 1, Raters: 1}) {
			t.Errorf("progress = %+v, %v", all, err)
		}
		if p, err := a.Progress(ctx, d.ID, 7); err != nil || p != (Progress{Items: 2, Mine: 1, Raters: 1}) {
			t.Errorf("progress = %+v, %v", p, err)
		}
		r, err := a.Report(ctx, d.ID)
		must(t, err)
		if want := (Report{
			Items:  2,
			Raters: []RaterProgress{{RaterID: 7, Labeled: 1, Skipped: 1}},
			MRs: []MRProgress{
				{ProjectID: 42, MRIID: 1, MergeSHA: "abcdef1", Labels: 1},
				{ProjectID: 42, MRIID: 2, MergeSHA: "abcdef1", Skips: 1, NoAccess: 1},
			},
		}); !reflect.DeepEqual(r, want) {
			t.Errorf("report = %+v, want %+v", r, want)
		}
		rows := 0
		must(t, a.ExportRows(ctx, d.ID, func(ExportRow) error { rows++; return nil }))
		answers, err := a.Answers(ctx, d.ID, 7)
		must(t, err)
		events, err := a.ListEvents(ctx, d.ID)
		must(t, err)
		if rows != 2 || len(answers) != 2 || len(events) != 1 {
			t.Errorf("%d rows exported, %d answers, %d events, want 2, 2 and 1", rows, len(answers), len(events))
		}

		// And a's changes go by its own rows: "new" is free, "low" isn't
		// retired, "high" isn't used, and numbering goes on from its own.
		must(t, a.AddKey(ctx, d.ID, "new", Event{At: t0, By: rita, Kind: "label_added"}))
		must(t, a.SetLabel(ctx, d.ID, 42, 2, 8, "low", t0))
		must(t, a.DeleteKey(ctx, d.ID, "high"))
		got.Members = nil
		must(t, a.UpdateDataset(ctx, got))
		if added, _, err := a.AddItems(ctx, d.ID, []Item{item(3)}); err != nil || added != 1 {
			t.Errorf("added %d, %v, want 1", added, err)
		}
		for what, want := range map[string]int{
			"SELECT MAX(position) FROM label_keys WHERE forge_id = ?": 2, // 0 and 1 came first
			"SELECT MAX(seq) FROM items WHERE forge_id = ?":           3,
			"SELECT MAX(seq) FROM dataset_events WHERE forge_id = ?":  2,
		} {
			var n int
			must(t, past(s, func(tx *sql.Tx) error { return tx.QueryRowContext(ctx, s.q(what), a.id).Scan(&n) }))
			if n != want {
				t.Errorf("%s: %d, want %d", what, n, want)
			}
		}
		if after := rowsOf(t, s, b.id); !reflect.DeepEqual(after, before) {
			t.Errorf("the other forge's rows changed\nbefore: %v\nafter:  %v", before, after)
		}
	})
}

// The database itself refuses a row that belongs to one forge and points at
// another's dataset or MR. Row-level security doesn't catch that: the row is
// the first forge's own.
func TestRowsCannotPointAcrossForges(t *testing.T) {
	// A new row for each table that points at a dataset or an MR.
	inserts := map[string]string{
		"label_keys":      "INSERT INTO label_keys (forge_id, dataset_id, key, retired, position) VALUES (?, ?, 'new', 0, 9)",
		"dataset_members": "INSERT INTO dataset_members (forge_id, dataset_id, kind, ref) VALUES (?, ?, 'user', '9')",
		"dataset_events":  "INSERT INTO dataset_events (forge_id, dataset_id, id, seq, at, actor_id, actor, kind, detail) VALUES (?, ?, 'new', 9, '', 9, 'bo', 'renamed', '{}')",
		"items":           "INSERT INTO items (forge_id, dataset_id, project_id, mr_iid, merge_sha, head_sha, sampled_by, added_at, seq) VALUES (?, ?, 42, 9, 'abcdef1', '1111111', 'all', '', 9)",
		"answers":         "INSERT INTO answers (forge_id, dataset_id, project_id, mr_iid, rater_id, key, answered_at) VALUES (?, ?, 42, 1, 9, 'low', '')",
	}
	// These point at a forge and nothing else.
	top := map[string]bool{"forges": true, "datasets": true, "sessions": true}
	eachStore(t, func(t *testing.T, s *Store) {
		a, b := seedForge(t, s), seedForge(t, s)
		seedEverything(t, a)
		theirs := seedEverything(t, b)
		for _, table := range tables(t, s) {
			if top[table] {
				continue
			}
			insert, ok := inserts[table]
			if !ok {
				t.Errorf("%s has no entry in the test", table)
				continue
			}
			add := func(forgeID string) error {
				return past(s, func(tx *sql.Tx) error {
					_, err := tx.ExecContext(ctx, s.q(insert), forgeID, theirs.ID)
					return err
				})
			}
			if err := add(a.id); err == nil || !strings.Contains(strings.ToLower(err.Error()), "foreign key") {
				t.Errorf("%s took a row that points at another forge's: %v", table, err)
			}
			if err := add(b.id); err != nil {
				t.Errorf("%s: the same row under the dataset's own forge: %v", table, err)
			}
		}
	})
}

func TestDeleteForgeTakesEverything(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		gone, stays := seedForge(t, s), seedForge(t, s)
		seedEverything(t, gone)
		seedEverything(t, stays)
		had := rowsOf(t, s, gone.id)
		for _, table := range tables(t, s) {
			if len(had[table]) == 0 {
				t.Errorf("%s: seedEverything puts nothing in it, so this test says nothing about it", table)
			}
		}
		before := rowsOf(t, s, stays.id)
		must(t, s.DeleteForge(ctx, gone.id))
		for _, table := range tables(t, s) {
			var n int
			must(t, past(s, func(tx *sql.Tx) error {
				return tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n)
			}))
			if n != len(before[table]) {
				t.Errorf("%s has %d rows after, want the other forge's %d", table, n, len(before[table]))
			}
		}
		if after := rowsOf(t, s, stays.id); !reflect.DeepEqual(after, before) {
			t.Errorf("the other forge's rows changed\nbefore: %v\nafter:  %v", before, after)
		}
		if err := s.DeleteForge(ctx, gone.id); !errors.Is(err, ErrNotFound) {
			t.Errorf("deleting it again: %v, want ErrNotFound", err)
		}
	})
}

func TestForgeCounts(t *testing.T) {
	eachStore(t, func(t *testing.T, s *Store) {
		f, other := seedForge(t, s), seedForge(t, s)
		seedEverything(t, other)
		if n, err := s.ForgeCounts(ctx, f.id); err != nil || n != (ForgeCounts{}) {
			t.Errorf("a new forge has %+v, %v", n, err)
		}
		seedEverything(t, f)
		seedDataset(t, f)
		// A label and a skip are both answers.
		if n, err := s.ForgeCounts(ctx, f.id); err != nil || n != (ForgeCounts{Datasets: 2, Answers: 2, Sessions: 1}) {
			t.Errorf("counts = %+v, %v", n, err)
		}
	})
}
