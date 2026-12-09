// Package certs serves a TLS certificate from files that may be replaced
// while the server runs, as certbot and most renewal scripts do.
package certs

import (
	"crypto/tls"
	"fmt"
	"log/slog"
	"os"
	"sync"
)

// Reloader hands out the certificate in certFile and keyFile, reading them
// again whenever either file changes.
type Reloader struct {
	certFile, keyFile string

	mu     sync.Mutex
	cert   *tls.Certificate
	stamp  string // modification times and sizes the certificate was read at
	failed string // stamp of the last pair that failed to load, logged once
}

// New loads the pair once, so a wrong path or a broken file stops the
// server at startup rather than at the first visitor.
func New(certFile, keyFile string) (*Reloader, error) {
	r := &Reloader{certFile: certFile, keyFile: keyFile}
	stamp, err := r.stampNow()
	if err != nil {
		return nil, err
	}
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("TLS certificate: %w", err)
	}
	r.cert, r.stamp = &cert, stamp
	return r, nil
}

// GetCertificate fits tls.Config.GetCertificate. When the files have
// changed it loads them again; if they don't load (say, halfway through a
// renewal), it keeps serving the last good certificate and tries again on
// the next connection after another change.
func (r *Reloader) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	stamp, err := r.stampNow()
	if err != nil || stamp == r.stamp || stamp == r.failed {
		return r.cert, nil
	}
	cert, err := tls.LoadX509KeyPair(r.certFile, r.keyFile)
	if err != nil {
		slog.Error("TLS certificate changed but doesn't load, still serving the previous one", "err", err)
		r.failed = stamp
		return r.cert, nil
	}
	slog.Info("TLS certificate reloaded", "file", r.certFile)
	r.cert, r.stamp, r.failed = &cert, stamp, ""
	return r.cert, nil
}

func (r *Reloader) stampNow() (string, error) {
	var s string
	for _, f := range []string{r.certFile, r.keyFile} {
		fi, err := os.Stat(f)
		if err != nil {
			return "", fmt.Errorf("TLS certificate: %w", err)
		}
		s += fmt.Sprintf("%d/%d;", fi.ModTime().UnixNano(), fi.Size())
	}
	return s, nil
}
