package manage

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/DigasNikas/pullabel-annotate/internal/forge"
)

// Result is what one check found.
type Result struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok, warn, fail or skip
	Detail string `json:"detail"`
}

// Test tests the connection with this slug.
func (m *Manager) Test(ctx context.Context, slug string) ([]Result, error) {
	c, err := m.Find(ctx, slug)
	if err != nil {
		return nil, err
	}
	return m.TestConn(ctx, c)
}

// TestConn asks a forge whether it answers and knows the app people sign in
// with. The connection's kind, address and client ID are enough: it needn't be
// stored. Nobody is signed in. What the forge answered is never in the results:
// its address can be anything this machine reaches.
func (m *Manager) TestConn(ctx context.Context, c forge.Conn) ([]Result, error) {
	c = c.Normalize()
	if err := askable(c); err != nil {
		return nil, err
	}
	client := &http.Client{
		Timeout: m.timeout,
		// A redirect is an answer too. Where to ask isn't up to the forge.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	answers := m.testForge(ctx, client, c)
	if answers.Status != "ok" {
		return []Result{answers, {"app", "skip", "the forge has to answer first"}}, nil
	}
	return []Result{answers, m.testApp(ctx, client, c)}, nil
}

// askable says whether there can be a forge to ask at this address: one of a
// kind Pullabel knows.
func askable(c forge.Conn) error {
	err := forge.CheckKind(c.Kind)
	if err == nil {
		err = forge.CheckURL(c.URL)
	}
	if err != nil {
		return Refused{Why: err.Error()}
	}
	return nil
}

// testForge asks who's signed in, as every sign-in does, but without a token.
// Each forge's API refuses that with a message. A website, a proxy or a forge of
// another kind answers something else.
func (m *Manager) testForge(ctx context.Context, client *http.Client, c forge.Conn) Result {
	api := c.APIURL()
	req, err := forge.NewRequest(ctx, "GET", api+"/user", nil)
	if err != nil {
		return Result{"forge", "fail", err.Error()}
	}
	res, err := client.Do(req)
	if err != nil {
		return Result{"forge", "fail", api + ": " + m.whyNot(err)}
	}
	defer res.Body.Close()
	var answer struct {
		Message string `json:"message"`
	}
	json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&answer)
	switch {
	case res.StatusCode >= 500:
		return Result{"forge", "fail", api + " answers with a server error"}
	case answer.Message == "", !slices.Contains(refusals, res.StatusCode):
		return Result{"forge", "fail", api + " answers, but not as " + c.Kind + "'s API does: check --kind and --url"}
	}
	return Result{"forge", "ok", api + " answers"}
}

// refusals are what a forge answers without a token. The last two are GitHub's
// for those who ask often.
var refusals = []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests}

// testApp asks the forge, without signing in, whether it knows the app.
func (m *Manager) testApp(ctx context.Context, client *http.Client, c forge.Conn) Result {
	if c.ClientID == "" {
		return Result{"app", "skip", "there's none, so people can only sign in with personal access tokens"}
	}
	unclear := Result{"app", "skip", "couldn't tell whether the forge knows client ID " + c.ClientID}
	if c.Kind == "github" {
		_, err := forge.NewGitHubDevice(c.URL, c.ClientID, client).Start(ctx)
		var (
			refused     forge.ErrOAuth
			unreachable *url.Error
		)
		switch {
		case err == nil:
			return Result{"app", "ok", "the GitHub App " + c.ClientID + " signs people in with device flow"}
		case errors.As(err, &unreachable):
			return Result{"app", "fail", c.URL + ": " + m.whyNot(err)}
		case errors.As(err, &refused) && refused.Code == "device_flow_disabled":
			return Result{"app", "fail", "the GitHub App " + c.ClientID + " needs Enable Device Flow ticked"}
		case errors.As(err, &refused), strings.Contains(err.Error(), "status 404"):
			return Result{"app", "fail", "GitHub doesn't accept client ID " + c.ClientID + ": copy the Client ID from the GitHub App's page"}
		}
		return unclear
	}
	// The authorize page sends everyone to sign in first, known app or not.
	// The token endpoint answers without signing in: a made-up code is refused
	// as invalid_grant for an app it knows, invalid_client for one it doesn't
	// (or one made confidential).
	path := "/oauth/token"
	if c.Kind != "gitlab" {
		path = "/login/oauth/access_token"
	}
	form := url.Values{
		"client_id": {c.ClientID}, "grant_type": {"authorization_code"}, "code": {"pullabel-check"},
		"redirect_uri": {m.publicURL + "/callback"}, "code_verifier": {"pullabel-check-pullabel-check-pullabel-check-pullabel-check"},
	}
	req, err := forge.NewRequest(ctx, "POST", c.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		return Result{"app", "fail", err.Error()}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := client.Do(req)
	if err != nil {
		return Result{"app", "fail", c.URL + path + ": " + m.whyNot(err)}
	}
	defer res.Body.Close()
	var answer struct {
		Error string `json:"error"`
	}
	json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&answer)
	switch {
	case answer.Error == "invalid_client":
		return Result{"app", "fail", "the forge doesn't accept client ID " + c.ClientID +
			": check it's the application's ID, and that the application isn't confidential"}
	case res.StatusCode >= 400 && res.StatusCode < 500 && answer.Error != "":
		return Result{"app", "ok", "the forge knows client ID " + c.ClientID}
	}
	return unclear
}

// whyNot says why a question got no answer, leaving out anything that came back.
func (m *Manager) whyNot(err error) string {
	var (
		network     *net.OpError
		certificate *tls.CertificateVerificationError
	)
	switch {
	case os.IsTimeout(err):
		return fmt.Sprintf("no answer within %v", m.timeout)
	case errors.As(err, &certificate):
		return "its certificate " + whyUntrusted(certificate.Err)
	case errors.As(err, &network):
		return network.Error()
	}
	return "something is there, but it doesn't answer as a web server: check http:// or https://"
}

// whyUntrusted says what's wrong with a certificate. Go's own errors have the
// names in it.
func whyUntrusted(err error) string {
	var (
		name      x509.HostnameError
		invalid   x509.CertificateInvalidError
		authority x509.UnknownAuthorityError
	)
	switch {
	case errors.As(err, &name):
		return "is for another name"
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return "has expired, or isn't valid yet"
	case errors.As(err, &authority):
		return "isn't from an authority this machine trusts"
	}
	return "isn't trusted here"
}
