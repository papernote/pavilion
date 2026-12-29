package term

import (
	"context"
	"io"
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		"zażółć 👩‍👧.txt":   "zażółć 👩‍👧.txt",
		"a\x1b[2Jb":        `a\x1b[2Jb`,
		"a\r\nb\x7f\u009b": `a\x0d\x0ab\x7f\x9b`,
		"a\u202egpj.exe":   `a\u202egpj.exe`,
		"a\u2028b":         `a\u2028b`,
	} {
		if got := Clean(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestReadLine(t *testing.T) {
	in := NewInput(strings.NewReader("one\r\ntwo"))
	for _, want := range []string{"one", "two"} {
		if got, err := in.ReadLine(context.Background()); err != nil || got != want {
			t.Fatalf("got %q, %v", got, err)
		}
	}
	if _, err := in.ReadLine(context.Background()); err != io.EOF {
		t.Fatal(err)
	}
	if _, err := NewInput(strings.NewReader(strings.Repeat("a", maxLine+1))).ReadLine(context.Background()); err == nil {
		t.Fatal("an endless line was accepted")
	}
	r, _ := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewInput(r).ReadLine(ctx); err != context.Canceled {
		t.Fatal(err)
	}
}
