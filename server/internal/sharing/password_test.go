package sharing

import (
	"bytes"
	"testing"
	"time"
)

func TestAccessToken(t *testing.T) {
	s := &Service{accessKey: bytes.Repeat([]byte{1}, 32)}
	locked := Received{ID: "a", password: &storedPassword{}}
	opens := func(token []byte, r Received) bool { return s.checkAccess(token)(r) == nil }
	soon := time.Now().Add(time.Minute).Unix()
	valid := s.accessToken("a", soon)
	if !opens(valid, locked) {
		t.Fatal("a valid token is refused")
	}
	if !opens(nil, Received{ID: "a"}) {
		t.Fatal("a link without a password needs a token")
	}
	later := bytes.Clone(valid)
	later[7]++
	foreign := (&Service{accessKey: bytes.Repeat([]byte{2}, 32)}).accessToken("a", soon)
	for name, token := range map[string][]byte{
		"missing": nil, "short": valid[:39], "expired": s.accessToken("a", time.Now().Unix()-1),
		"other link": s.accessToken("b", soon), "changed expiry": later, "other key": foreign,
	} {
		if opens(token, locked) {
			t.Errorf("%s: accepted", name)
		}
	}
}
