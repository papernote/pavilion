package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListRefusesHostileAnswers(t *testing.T) {
	node := `{"id":"` + strings.Repeat("ab", 16) + `","kind":"folder"}`
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
	defer srv.Close()
	c, err := New(Options{Server: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		body  string
		nodes int
		fails bool
	}{
		"empty":       {`{"nodes":[]}`, 0, false},
		"nodes":       {`{"nodes":[` + node + `,` + node + `]}`, 2, false},
		"no list":     {`{}`, 0, true},
		"null":        {`{"nodes":null}`, 0, true},
		"no ID":       {`{"nodes":[{}` + strings.Repeat(",{}", 1000) + `]}`, 0, true},
		"cut off":     {`{"nodes":[` + node, 0, true},
		"large value": {`{"nodes":[{"kind":"` + strings.Repeat("x", 3*maxListNode) + `"}]}`, 0, true},
	} {
		body = test.body
		nodes, err := c.AllNodes(t.Context())
		if len(nodes) != test.nodes || (err != nil) != test.fails {
			t.Errorf("%s: %d nodes, %v", name, len(nodes), err)
		}
		if name == "large value" && !errors.Is(err, errOversized) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
