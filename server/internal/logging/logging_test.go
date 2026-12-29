package logging

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("broken") }

func TestLoggerSurvivesBrokenSink(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "p.log")
	log, closer, err := New(path, brokenWriter{})
	if err != nil {
		t.Fatal(err)
	}
	log.Info("hello", "user", "a\nb")
	closer.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("hello")) {
		t.Fatalf("log = %q", data)
	}
	if bytes.Count(data, []byte("\n")) != 1 {
		t.Fatalf("log injection possible: %q", data)
	}
}
