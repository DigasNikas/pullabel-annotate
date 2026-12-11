package forge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// fakeGitHubLogin answers GitHub's device flow endpoints. It fails any
// request that carries a client secret: device flow doesn't need one.
func fakeGitHubLogin(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Method != "POST" || r.Header.Get("Accept") != "application/json" || r.Form.Get("client_id") != "Iv1.app" {
			t.Errorf("%s %s accept=%q form=%v", r.Method, r.URL.Path, r.Header.Get("Accept"), r.Form)
		}
		if r.Form.Has("client_secret") {
			t.Errorf("a client secret was sent to %s", r.URL.Path)
		}
		switch r.URL.Path {
		case "/login/device/code":
			fmt.Fprint(w, `{"device_code":"dev123","user_code":"WDJB-MJHT","verification_uri":"https://github.com/login/device","expires_in":900,"interval":5}`)
		case "/login/oauth/access_token":
			switch {
			case r.Form.Get("grant_type") == "urn:ietf:params:oauth:grant-type:device_code" && r.Form.Get("device_code") == "approved":
				fmt.Fprint(w, `{"access_token":"ghu_a","refresh_token":"ghr_r","expires_in":28800}`)
			case r.Form.Get("device_code") == "waiting":
				fmt.Fprint(w, `{"error":"authorization_pending"}`)
			case r.Form.Get("device_code") == "fast":
				fmt.Fprint(w, `{"error":"slow_down","interval":10}`)
			case r.Form.Get("device_code") == "old":
				fmt.Fprint(w, `{"error":"expired_token","error_description":"This 'device_code' has expired."}`)
			case r.Form.Get("grant_type") == "refresh_token" && r.Form.Get("refresh_token") == "ghr_r":
				fmt.Fprint(w, `{"access_token":"ghu_b","refresh_token":"ghr_s","expires_in":28800}`)
			default:
				fmt.Fprint(w, `{"error":"bad_refresh_token","error_description":"The refresh token passed is incorrect or expired."}`)
			}
		default:
			w.WriteHeader(404)
		}
	}))
}

func TestGitHubDeviceFlow(t *testing.T) {
	srv := fakeGitHubLogin(t)
	defer srv.Close()
	d := NewGitHubDevice(srv.URL, "Iv1.app", srv.Client())
	ctx := context.Background()

	code, err := d.Start(ctx)
	if err != nil || code.DeviceCode != "dev123" || code.UserCode != "WDJB-MJHT" || code.VerificationURI != "https://github.com/login/device" || code.Interval != 5 || code.ExpiresIn != 900 {
		t.Fatalf("start = %+v, %v", code, err)
	}

	tok, err := d.Poll(ctx, "approved")
	if err != nil || tok.AccessToken != "ghu_a" || tok.RefreshToken != "ghr_r" {
		t.Fatalf("approved = %+v, %v", tok, err)
	}
	var pending ErrPending
	if _, err := d.Poll(ctx, "waiting"); !errors.As(err, &pending) || pending.Interval != 0 {
		t.Fatalf("waiting: %v", err)
	}
	if _, err := d.Poll(ctx, "fast"); !errors.As(err, &pending) || pending.Interval != 10 {
		t.Fatalf("slow down: %v", err)
	}
	var refused ErrOAuth
	if _, err := d.Poll(ctx, "old"); !errors.As(err, &refused) || refused.Code != "expired_token" {
		t.Fatalf("expired: %v", err)
	}

	tok, err = d.Refresh(ctx, "ghr_r")
	if err != nil || tok.AccessToken != "ghu_b" || tok.RefreshToken != "ghr_s" {
		t.Fatalf("refresh = %+v, %v", tok, err)
	}
	if _, err := d.Refresh(ctx, "nope"); !errors.As(err, &refused) {
		t.Fatalf("bad refresh: %v", err)
	}
}

// GitHub refuses a device sign-in with a 200 and an error, for instance
// when the app hasn't Enable Device Flow ticked; that's the error to report.
func TestGitHubDeviceStartRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"error":"device_flow_disabled","error_description":"Device Flow must be explicitly enabled for this App"}`))
	}))
	defer srv.Close()
	_, err := NewGitHubDevice(srv.URL, "c", nil).Start(context.Background())
	var refused ErrOAuth
	if !errors.As(err, &refused) || refused.Code != "device_flow_disabled" {
		t.Fatalf("err = %v, want ErrOAuth device_flow_disabled", err)
	}
}
