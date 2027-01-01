package forge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// What signs people in asks as `forge test` does, so that the one working says
// something about the other.
func TestRequestsSayTheyreFromPullabel(t *testing.T) {
	ctx := context.Background()
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if got := r.UserAgent(); got != "pullabel-annotate" {
			t.Errorf("%s %s is from %q", r.Method, r.URL.Path, got)
		}
		w.Write([]byte("{}"))
	}))
	defer srv.Close()
	for _, kind := range []string{"gitlab", "github", "gitea", "forgejo"} {
		before := asked
		who := Conn{Kind: kind, URL: srv.URL}.Identity()
		who.Identity(ctx, "token")
		who.PersonalToken(ctx, "token")
		if asked == before {
			t.Errorf("%s wasn't asked anything", kind)
		}
	}
	app, before := NewGitHubDevice(srv.URL, "app-1", nil), asked
	app.Start(ctx)
	app.Poll(ctx, "code")
	app.Refresh(ctx, "token")
	if asked != before+3 {
		t.Errorf("signing in on GitHub asked %d times, want 3", asked-before)
	}
}
