package api

import (
	"fmt"
	"net/http"

	"pavilion/server/internal/auth"
)

func (a *authHandlers) totp(w http.ResponseWriter, r *http.Request) error {
	enabled, err := a.auth.TOTPEnabled(r.Context(), caller(r).UserID)
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, struct {
		Enabled bool `json:"enabled"`
	}{enabled})
}

func (a *authHandlers) enableTOTP(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		CurrentAuthKey Bytes  `json:"current_auth_key"`
		Secret         Bytes  `json:"secret"`
		Code           string `json:"code"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	if err := checkKey("current_auth_key", in.CurrentAuthKey); err != nil {
		return err
	}
	if len(in.Secret) != auth.TOTPSecretLen {
		return BadRequest(fmt.Sprintf("secret must be %d bytes", auth.TOTPSecretLen))
	}
	if err := a.auth.EnableTOTP(r.Context(), caller(r), in.CurrentAuthKey, in.Secret, in.Code, ClientIP(r)); err != nil {
		return err
	}
	return noContent(w, nil)
}

func (a *authHandlers) disableTOTP(w http.ResponseWriter, r *http.Request) error {
	authKey, err := readAuthKey(w, r)
	if err != nil {
		return err
	}
	if err := a.auth.DisableTOTP(r.Context(), caller(r), authKey, ClientIP(r)); err != nil {
		return err
	}
	return noContent(w, nil)
}
