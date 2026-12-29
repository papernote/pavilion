package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"pavilion/cli/internal/crypto"
)

// valueReader limits the whole body and, between two resets of value, the size of one JSON value.
type valueReader struct {
	r           io.Reader
	total       int64
	value       int64
	unreachable error
}

func (v *valueReader) Read(p []byte) (int, error) {
	if v.total <= 0 || v.value <= 0 {
		return 0, errOversized
	}
	n, err := v.r.Read(p[:min(int64(len(p)), v.total, v.value)])
	v.total -= int64(n)
	v.value -= int64(n)
	if err != nil && err != io.EOF {
		v.unreachable = err
	}
	return n, err
}

// decodeNodes reads {"nodes":[...]} one node at a time, so that a hostile list cannot fill the memory.
func decodeNodes(body io.Reader) ([]Node, error) {
	in := &valueReader{r: body, total: maxList, value: maxListNode}
	nodes, err := readNodes(json.NewDecoder(in), in)
	switch {
	case err == nil:
		return nodes, nil
	case in.unreachable != nil:
		return nil, &NetworkError{in.unreachable}
	case errors.Is(err, errOversized):
		return nil, errOversized
	}
	return nil, fmt.Errorf("the server sent an invalid response: %w", err)
}

func readNodes(d *json.Decoder, in *valueReader) ([]Node, error) {
	for _, want := range []json.Token{json.Delim('{'), "nodes", json.Delim('[')} {
		if got, err := d.Token(); err != nil {
			return nil, err
		} else if got != want {
			return nil, errors.New("a list of items was expected")
		}
	}
	var nodes []Node
	for d.More() {
		if len(nodes) == maxListNodes {
			return nil, errOversized
		}
		in.value = maxListNode
		var n Node
		if err := d.Decode(&n); err != nil {
			return nil, err
		}
		if n.ID == (crypto.ID{}) {
			return nil, errors.New("an item has no ID")
		}
		nodes = append(nodes, n)
	}
	in.value = maxListNode
	for _, want := range []json.Token{json.Delim(']'), json.Delim('}')} {
		if got, err := d.Token(); err != nil {
			return nil, err
		} else if got != want {
			return nil, errors.New("the list of items does not end")
		}
	}
	return nodes, nil
}
