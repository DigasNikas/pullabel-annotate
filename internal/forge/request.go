package forge

import (
	"context"
	"io"
	"net/http"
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
