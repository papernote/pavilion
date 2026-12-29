package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"time"

	"pavilion/server/internal/config"
)

const healthTimeout = 5 * time.Second

func (c command) health(ctx context.Context, args []string) error {
	fs, file := c.flags("health", "")
	cfg, err := c.load(fs, file, args, 0)
	if err != nil {
		return err
	}
	url, err := healthURL(cfg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := &http.Client{
		// The probe sends nothing secret to its own listener, whose certificate may be self-signed.
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("unhealthy: %s", res.Status)
	}
	fmt.Fprintln(c.stdout, "ok")
	return nil
}

func healthURL(cfg *config.Config) (string, error) {
	host, port, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return "", err
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	scheme := "https"
	if cfg.InsecureHTTP {
		scheme = "http"
	}
	return scheme + "://" + net.JoinHostPort(host, port) + "/healthz", nil
}
