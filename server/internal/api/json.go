package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"strconv"
	"time"

	"pavilion/server/internal/database"
	"pavilion/server/internal/files"
	"pavilion/server/internal/identity"
)

// DefaultBodyLimit suits ordinary JSON requests; bulk endpoints pass their own limit.
const DefaultBodyLimit = 1 << 20

const (
	// smallMemory is what a request may hold without counting towards the limits below.
	smallMemory = 64 << 10
	userBodies  = 4
)

// Error is a failure that is safe to show to the client.
type Error struct {
	Status     int
	Code       string
	Message    string
	RetryAfter time.Duration
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func NewError(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

func BadRequest(message string) *Error {
	return NewError(http.StatusBadRequest, "bad_request", message)
}

func Unauthorized(message string) *Error {
	return NewError(http.StatusUnauthorized, "unauthorized", message)
}

func Forbidden(message string) *Error {
	return NewError(http.StatusForbidden, "forbidden", message)
}

func NotFound(message string) *Error {
	return NewError(http.StatusNotFound, "not_found", message)
}

func Conflict(message string) *Error {
	return NewError(http.StatusConflict, "conflict", message)
}

func Gone(message string) *Error {
	return NewError(http.StatusGone, "gone", message)
}

func TooLarge(message string) *Error {
	return NewError(http.StatusRequestEntityTooLarge, "too_large", message)
}

func RateLimited(retryAfter time.Duration) *Error {
	return &Error{http.StatusTooManyRequests, "rate_limited", "too many requests, try again later", retryAfter}
}

// Bytes is encoded as base64url without padding.
type Bytes []byte

func (b Bytes) MarshalText() ([]byte, error) {
	return base64.RawURLEncoding.AppendEncode(nil, b), nil
}

func (b *Bytes) UnmarshalText(text []byte) error {
	out, err := base64.RawURLEncoding.Strict().AppendDecode([]byte{}, text)
	if err != nil {
		return errors.New("invalid base64url")
	}
	*b = out
	return nil
}

func isJSON(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mt == "application/json"
}

func changesState(r *http.Request) bool {
	return r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions
}

// holdBody buffers a JSON body of ordinary size, so that a slow sender is authenticated again once it has arrived.
func holdBody(r *http.Request, slots *files.Slots, userID string) (release func(), held bool, err error) {
	release = func() {}
	if !changesState(r) || !isJSON(r) || r.ContentLength == 0 || r.ContentLength > DefaultBodyLimit {
		return release, false, nil
	}
	if r.ContentLength < 0 || r.ContentLength > smallMemory {
		if release, err = slots.Wait(r.Context(), userID); err != nil {
			return func() {}, false, err
		}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, DefaultBodyLimit+1))
	if err != nil {
		return release, false, bodyError(err)
	}
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(body), r.Body), r.Body}
	return release, true, nil
}

// DecodeJSON reads one JSON value of at most limit bytes, rejecting unknown and duplicate fields.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any, limit int64) error {
	if !isJSON(r) {
		return BadRequest("Content-Type must be application/json")
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return bodyError(err)
	}
	if err := json.Unmarshal(body, dst, json.RejectUnknownMembers(true)); err != nil {
		return jsonError(err)
	}
	return nil
}

func bodyError(err error) error {
	if e, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return TooLarge(fmt.Sprintf("request body exceeds %d bytes", e.Limit))
	}
	return BadRequest("request body could not be read")
}

func jsonError(err error) error {
	if se, ok := errors.AsType[*json.SemanticError](err); ok && se.JSONPointer != "" {
		return BadRequest("invalid JSON field " + string(se.JSONPointer))
	}
	return BadRequest("invalid JSON")
}

// accessError translates the failures of identity.Recheck, which any handler may return.
func accessError(err error) error {
	switch {
	case errors.Is(err, identity.ErrSignedOut):
		return Unauthorized(identity.ErrSignedOut.Error())
	case errors.Is(err, identity.ErrNotAdmin):
		return Forbidden(identity.ErrNotAdmin.Error())
	case errors.Is(err, identity.ErrDeviceRemoved):
		return NewError(http.StatusForbidden, "device_required", identity.ErrDeviceRemoved.Error())
	}
	return err
}

// WriteJSON encodes v, turning nil slices into empty lists.
func WriteJSON(w http.ResponseWriter, status int, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(body)
	return nil
}

// WriteError sends an *Error as is and hides any other error behind a logged internal error.
func WriteError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	apiErr, ok := errors.AsType[*Error](accessError(err))
	if !ok {
		if r.Context().Err() == nil {
			log.Error("request failed", "request_id", RequestID(r.Context()), "error", err)
		}
		apiErr = NewError(http.StatusInternalServerError, "internal", "internal server error")
		if database.IsFull(err) {
			apiErr = NewError(http.StatusInsufficientStorage, "server_full", "the server has no free space")
		}
	}
	if apiErr.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(apiErr.RetryAfter.Seconds()))))
	}
	type detail struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	WriteJSON(w, apiErr.Status, struct {
		Error detail `json:"error"`
	}{detail{apiErr.Code, apiErr.Message}})
}
