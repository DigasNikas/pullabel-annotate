package main

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"time"
)

// healthURL is the /healthz address of a server started with the same
// settings: LISTEN_ADDR (":8080" when unset), over HTTPS when TLS_CERT_FILE
// is set. A wildcard host means "every interface", so it asks loopback.
func healthURL(getenv func(string) string) (string, error) {
	addr := getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("LISTEN_ADDR must be host:port or :port, got %q", addr)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	scheme := "http"
	if getenv("TLS_CERT_FILE") != "" {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(host, port) + "/healthz", nil
}

// runHealthcheck asks the running server whether it's up, for the image's
// HEALTHCHECK: the image has no shell or curl to do it.
func runHealthcheck(getenv func(string) string) error {
	url, err := healthURL(getenv)
	if err != nil {
		return err
	}
	c := &http.Client{
		Timeout: 3 * time.Second,
		// The certificate names the public host, not the loopback address
		// asked here, and only the server's liveness is being checked.
		Transport: &http.Transport{TLSClientConfig: &tls.Config{ // nosemgrep: bypass-tls-verification
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true,
		}},
	}
	resp, err := c.Get(url)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", url, resp.Status)
	}
	return nil
}
