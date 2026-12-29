package crypto

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	metadataBlock = 256
	MaxNameLength = 255
)

// Metadata is decrypted node metadata; nil fields are absent and unknown fields survive a rewrite.
type Metadata struct {
	Name        string
	Mime        *string
	Size        *int64
	Modified    *int64
	Description *string

	raw map[string]json.RawMessage
}

func NewFileMetadata(name, mime string, size, modified int64, description string) *Metadata {
	return &Metadata{Name: name, Mime: &mime, Size: &size, Modified: &modified, Description: &description}
}

func NewFolderMetadata(name string) *Metadata { return &Metadata{Name: name} }

// DecodeMetadata treats its input as untrusted; the name still needs CheckDiskName before disk use.
func DecodeMetadata(plaintext []byte) (*Metadata, error) {
	if !utf8.Valid(plaintext) {
		return nil, fmt.Errorf("%w: metadata is not valid UTF-8", ErrMalformed)
	}
	// A map keeps field names case-sensitive, which struct decoding does not.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(plaintext, &raw); err != nil {
		return nil, fmt.Errorf("%w: metadata JSON", ErrMalformed)
	}
	m := &Metadata{raw: raw}
	version, err := field[json.Number](raw, "v")
	if err != nil {
		return nil, err
	}
	if version == nil {
		return nil, fmt.Errorf("%w: metadata has no version", ErrMalformed)
	}
	if *version != "1" {
		return nil, fmt.Errorf("%w: metadata version %s", ErrUnsupportedVersion, *version)
	}
	name, err := field[string](raw, "name")
	if err != nil {
		return nil, err
	}
	if name == nil {
		return nil, fmt.Errorf("%w: metadata has no name", ErrMalformed)
	}
	m.Name = *name
	if m.Mime, err = field[string](raw, "mime"); err != nil {
		return nil, err
	}
	if m.Size, err = field[int64](raw, "size"); err != nil {
		return nil, err
	}
	if m.Modified, err = field[int64](raw, "modified"); err != nil {
		return nil, err
	}
	if m.Description, err = field[string](raw, "description"); err != nil {
		return nil, err
	}
	if err := m.validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	return m, nil
}

func field[T any](raw map[string]json.RawMessage, name string) (*T, error) {
	value, ok := raw[name]
	if !ok {
		return nil, nil
	}
	var out *T
	// json.Number also accepts a quoted number, so strings are excluded for it.
	_, number := any(out).(*json.Number)
	if err := json.Unmarshal(value, &out); err != nil || out == nil || (number && value[0] == '"') {
		return nil, fmt.Errorf("%w: metadata field %q", ErrMalformed, name)
	}
	return out, nil
}

func (m *Metadata) validate() error {
	if !utf8.ValidString(m.Name) || m.Name == "" || utf8.RuneCountInString(m.Name) > MaxNameLength {
		return fmt.Errorf("name must be 1 to %d characters", MaxNameLength)
	}
	if m.Size != nil && *m.Size < 0 {
		return fmt.Errorf("size must not be negative")
	}
	for _, s := range []*string{m.Mime, m.Description} {
		if s != nil && !utf8.ValidString(*s) {
			return fmt.Errorf("text is not valid UTF-8")
		}
	}
	return nil
}

// Encode returns the space-padded plaintext to seal.
func (m *Metadata) Encode() ([]byte, error) {
	if err := m.validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidArgument, err)
	}
	var buf bytes.Buffer
	buf.WriteString(`{"v":1`)
	writeField(&buf, "name", &m.Name)
	writeField(&buf, "mime", m.Mime)
	writeField(&buf, "size", m.Size)
	writeField(&buf, "modified", m.Modified)
	writeField(&buf, "description", m.Description)
	for _, name := range slices.Sorted(maps.Keys(m.raw)) {
		switch name {
		case "v", "name", "mime", "size", "modified", "description":
		default:
			writeRaw(&buf, name, m.raw[name])
		}
	}
	buf.WriteByte('}')
	if rest := buf.Len() % metadataBlock; rest != 0 {
		buf.WriteString(strings.Repeat(" ", metadataBlock-rest))
	}
	return buf.Bytes(), nil
}

func writeField[T any](buf *bytes.Buffer, name string, value *T) {
	if value != nil {
		writeRaw(buf, name, encodeJSON(value))
	}
}

func writeRaw(buf *bytes.Buffer, name string, value []byte) {
	buf.WriteByte(',')
	buf.Write(encodeJSON(name))
	buf.WriteByte(':')
	buf.Write(value)
}

func encodeJSON(value any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		panic(err)
	}
	return bytes.TrimRight(buf.Bytes(), "\n")
}

func SealMetadata(nodeKey Key, nodeID ID, m *Metadata) ([]byte, error) {
	plaintext, err := m.Encode()
	if err != nil {
		return nil, err
	}
	return Seal(nodeKey, MetadataContext(nodeID), plaintext)
}

func OpenMetadata(nodeKey Key, nodeID ID, envelope []byte) (*Metadata, error) {
	plaintext, err := Open(nodeKey, MetadataContext(nodeID), envelope)
	if err != nil {
		return nil, err
	}
	return DecodeMetadata(plaintext)
}

// CheckDiskName must pass before a decrypted name is used as a path component.
func CheckDiskName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return ErrUnsafeName
	}
	return nil
}
