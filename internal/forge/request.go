package forge

import (
	"context"
	"io"
	"net/http"
	"strings"
)

// NewRequest is http.NewRequestWithContext for asking a forge: it says that
// Pullabel asks. Otherwise Go's library says it does, and Codeberg, for one,
// turns that away unless there's a token with it.
func NewRequest(ctx context.Context, method, url string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "pullabel-annotate")
	return req, nil
}

// hasNext reports whether a list goes on after a page of n entries. The
// page's length alone doesn't say: GitLab cuts a page first and then leaves
// out what the user can't see. It decides only without a Link header, which
// GitHub leaves out when everything fits on one page.
func hasNext(h http.Header, n, perPage int) bool {
	if link := strings.Join(h.Values("Link"), ","); link != "" {
		return strings.Contains(link, `rel="next"`)
	}
	return n >= perPage
}
