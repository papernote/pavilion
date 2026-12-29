package term

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

const maxLine = 4096

// Input reads lines and hidden secrets from one stream, normally standard input.
type Input struct {
	file *os.File
	r    *bufio.Reader
}

func NewInput(r io.Reader) *Input {
	in := &Input{r: bufio.NewReader(r)}
	if f, ok := r.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		in.file = f
	}
	return in
}

// Interactive reports whether a person can answer.
func (in *Input) Interactive() bool { return in.file != nil }

// ReadLine returns one line without its line ending.
func (in *Input) ReadLine(ctx context.Context) (string, error) {
	return await(ctx, func() (string, error) {
		var line []byte
		for {
			c, err := in.r.ReadByte()
			if err == io.EOF && len(line) > 0 {
				break
			}
			if err != nil {
				return "", err
			}
			if c == '\n' {
				break
			}
			if len(line) == maxLine {
				return "", errors.New("input line is too long")
			}
			line = append(line, c)
		}
		return strings.TrimSuffix(string(line), "\r"), nil
	})
}

// ReadHidden prompts on w and reads a line without echoing it.
func (in *Input) ReadHidden(ctx context.Context, w io.Writer, prompt string) (string, error) {
	if in.file == nil {
		return "", errors.New("standard input is not a terminal")
	}
	fd := int(in.file.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return "", err
	}
	fmt.Fprint(w, prompt)
	secret, err := await(ctx, func() (string, error) {
		b, err := term.ReadPassword(fd)
		return string(b), err
	})
	// An interrupted read leaves echo switched off.
	term.Restore(fd, state)
	fmt.Fprintln(w)
	return secret, err
}

func await(ctx context.Context, read func() (string, error)) (string, error) {
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		text, err := read()
		done <- result{text, err}
	}()
	select {
	case r := <-done:
		return r.text, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
