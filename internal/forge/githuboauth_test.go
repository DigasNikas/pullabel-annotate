package forge

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGitHubOAuthExchangeAndRefresh(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/login/oauth/access_token" || r.Method != "POST" || r.Header.Get("Accept") != "application/json" {
			t.Errorf("%s %s accept=%q", r.Method, r.URL.Path, r.Header.Get("Accept"))
		}
		r.ParseForm()
		if r.Form.Get("client_id") != "Iv1.app" || r.Form.Get("client_secret") != "shh" {
			t.Errorf("client = %q %q", r.Form.Get("client_id"), r.Form.Get("client_secret"))
		}
		switch {
		case r.Form.Get("code") == "good":
			if r.Form.Get("code_verifier") != "v" || r.Form.Get("redirect_uri") != "https://pullabel.example.com/callback" {
				t.Errorf("form = %v", r.Form)
			}
			fmt.Fprint(w, `{"access_token":"ghu_a","refresh_token":"ghr_r","expires_in":28800,"token_type":"bearer"}`)
		case r.Form.Get("grant_type") == "refresh_token" && r.Form.Get("refresh_token") == "ghr_r":
			fmt.Fprint(w, `{"access_token":"ghu_b","refresh_token":"ghr_s","expires_in":28800}`)
		default:
			// GitHub reports OAuth errors with status 200.
			fmt.Fprint(w, `{"error":"bad_verification_code","error_description":"The code passed is incorrect or expired."}`)
		}
	}))
	defer srv.Close()
	o := NewGitHubOAuth(srv.URL, "Iv1.app", "shh", srv.Client())
	ctx := context.Background()

	tok, err := o.Exchange(ctx, "good", "v", "https://pullabel.example.com/callback")
	if err != nil || tok.AccessToken != "ghu_a" || tok.RefreshToken != "ghr_r" || tok.ExpiresIn != 28800 {
		t.Fatalf("exchange = %+v, %v", tok, err)
	}
	tok, err = o.Refresh(ctx, "ghr_r")
	if err != nil || tok.AccessToken != "ghu_b" || tok.RefreshToken != "ghr_s" {
		t.Fatalf("refresh = %+v, %v", tok, err)
	}
	if _, err := o.Exchange(ctx, "stale", "v", "x"); err == nil || err.Error() != "The code passed is incorrect or expired." {
		t.Fatalf("bad code: %v", err)
	}
}
