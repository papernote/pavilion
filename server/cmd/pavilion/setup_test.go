package main

import (
	"context"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestSetupTokenIsOnlyPrinted(t *testing.T) {
	i := newInstance(t)
	if _, err := i.run(t, "cert"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stderr buffer
	done := make(chan error, 1)
	go func() { done <- command{i.env, strings.NewReader(""), io.Discard, &stderr}.run(ctx, nil) }()
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(stderr.String(), "server started"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("server did not start:\n%s", stderr.String())
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	match := regexp.MustCompile(`(?m)^    ([A-Za-z0-9_-]{43})$`).FindStringSubmatch(stderr.String())
	if match == nil {
		t.Fatalf("no setup token in:\n%s", stderr.String())
	}
	logged, err := os.ReadFile(i.path("logs/pavilion.log"))
	if err != nil {
		t.Fatal(err)
	}
	if len(logged) == 0 || strings.Contains(string(logged), match[1]) {
		t.Fatal("the setup token reached the log file")
	}
}
