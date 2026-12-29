package api

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"
	"strconv"
	"time"

	"pavilion/server/internal/files"
	"pavilion/server/internal/storage"
)

// domain translates the failures of the files, folders, uploads and sharing packages.
func domain(fn HandlerFunc) HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		err := fn(w, r)
		e, ok := errors.AsType[*files.Error](err)
		if !ok {
			return err
		}
		switch e.Kind {
		case files.Invalid:
			return BadRequest(e.Message)
		case files.NotFound:
			return NotFound(e.Message)
		case files.Conflict:
			return Conflict(e.Message)
		case files.Forbidden:
			return Forbidden(e.Message)
		case files.Gone:
			return Gone(e.Message)
		case files.TooLarge:
			return TooLarge(e.Message)
		case files.QuotaExceeded:
			return NewError(http.StatusRequestEntityTooLarge, "quota_exceeded", e.Message)
		case files.Busy:
			return &Error{http.StatusTooManyRequests, "rate_limited", e.Message, time.Second}
		}
		return err
	}
}

func actor(r *http.Request) files.Actor {
	return files.Actor{Principal: caller(r), IP: ClientIP(r)}
}

func checkID(field, id string) error {
	if !storage.ValidID(id) {
		return BadRequest(field + " must be 32 lowercase hexadecimal characters")
	}
	return nil
}

func checkOptionalID(field string, id *string) error {
	if id == nil {
		return nil
	}
	return checkID(field, *id)
}

func checkEnvelope(field string, err error) error {
	if err != nil {
		return BadRequest(field + ": " + err.Error())
	}
	return nil
}

func parseIndex(r *http.Request) (int64, bool) {
	index, err := strconv.ParseUint(r.PathValue("index"), 10, 31)
	return int64(index), err == nil
}

// optionalID tells an absent JSON field from null.
type optionalID struct {
	set bool
	id  *string
}

func (o *optionalID) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	o.set = true
	return json.UnmarshalDecode(d, &o.id)
}
