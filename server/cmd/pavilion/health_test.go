package main

import (
	"testing"

	"pavilion/server/internal/config"
)

func TestHealthCommand(t *testing.T) {
	i := newInstance(t)
	if _, err := i.run(t, "cert"); err != nil {
		t.Fatal(err)
	}
	if _, err := i.run(t, "health"); err == nil {
		t.Fatal("healthy although the server is not running")
	}
	stop := i.start(t)
	defer stop()
	if out, err := i.run(t, "health"); err != nil || out != "ok" {
		t.Fatalf("got %q, %v", out, err)
	}
}

func TestHealthURL(t *testing.T) {
	for listen, want := range map[string]string{
		":8443":          "https://127.0.0.1:8443/healthz",
		"0.0.0.0:8443":   "https://127.0.0.1:8443/healthz",
		"[::]:8443":      "https://127.0.0.1:8443/healthz",
		"[::1]:8443":     "https://[::1]:8443/healthz",
		"192.0.2.1:9000": "https://192.0.2.1:9000/healthz",
	} {
		if got, err := healthURL(&config.Config{Listen: listen}); err != nil || got != want {
			t.Errorf("%s: got %q, %v", listen, got, err)
		}
	}
}
