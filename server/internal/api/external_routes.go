package api

import (
	"database/sql"
	"errors"
	"net/http"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/auth"
	"pavilion/server/internal/devices"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/users"
)

type externalDevice struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	PublicKey  Bytes  `json:"public_key"`
	CreatedAt  int64  `json:"created_at"`
	LastSeenAt int64  `json:"last_seen_at"`
	LastIP     string `json:"last_ip"`
	Current    bool   `json:"current"`
}

func newExternalDevice(d devices.Device) *externalDevice {
	return &externalDevice{d.ID, d.Name, d.Kind, d.PublicKey, d.CreatedAt, d.LastSeenAt, d.LastIP, true}
}

type externalVault struct {
	Version                int64 `json:"version"`
	DeviceEnvelope         Bytes `json:"device_envelope"`
	AccountPrivateEnvelope Bytes `json:"account_private_envelope"`
}

func registerExternal(g *Group, d *Deps, tokens *admin.Tokens, service *auth.Service) {
	g.Handle("GET", "/me", func(w http.ResponseWriter, r *http.Request) error { return externalMe(w, r, d) })
	g.Handle("POST", "/vault/unlock", accountErrors(func(w http.ResponseWriter, r *http.Request) error {
		return externalUnlock(w, r, d, service)
	}))
	g.Handle("POST", "/devices", accountErrors(func(w http.ResponseWriter, r *http.Request) error {
		var in deviceRegistration
		if err := in.read(w, r); err != nil {
			return err
		}
		device, err := service.RegisterCLI(r.Context(), tokens, caller(r), in.CurrentAuthKey, in.VaultVersion, in.Device.device(), ClientIP(r))
		if err != nil {
			return err
		}
		return WriteJSON(w, http.StatusOK, newExternalDevice(device))
	}))
}

func externalMe(w http.ResponseWriter, r *http.Request, d *Deps) error {
	p := caller(r)
	// One snapshot keeps the envelopes consistent with the version during a rotation.
	tx, err := d.DB.Read().BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	user, err := users.Get(r.Context(), tx, p.UserID)
	if err != nil {
		return err
	}
	account, err := users.ByID(r.Context(), tx, p.UserID)
	if err != nil {
		return err
	}
	out := struct {
		User             users.User       `json:"user"`
		AccountPublicKey Bytes            `json:"account_public_key"`
		KDF              kdfView          `json:"kdf"`
		Scopes           []identity.Scope `json:"scopes"`
		Device           *externalDevice  `json:"device"`
		Vault            *externalVault   `json:"vault"`
	}{User: user, AccountPublicKey: account.AccountPublicKey, KDF: newKDFView(account.Password.KDF), Scopes: p.Scopes}
	if p.DeviceID != "" {
		device, err := devices.Get(r.Context(), tx, p.UserID, p.DeviceID)
		if errors.Is(err, devices.ErrNotFound) {
			return Unauthorized("the API token is missing or not valid")
		}
		if err != nil {
			return err
		}
		out.Device = newExternalDevice(device)
		out.Vault = &externalVault{account.VaultVersion, device.Envelope, account.AccountPrivate}
	}
	return WriteJSON(w, http.StatusOK, out)
}

// externalUnlock lets the CLI open the vault with the password before it registers its device.
func externalUnlock(w http.ResponseWriter, r *http.Request, d *Deps, service *auth.Service) error {
	authKey, err := readAuthKey(w, r)
	if err != nil {
		return err
	}
	p := caller(r)
	if _, err := service.ProvePassword(r.Context(), p, authKey, ClientIP(r)); err != nil {
		return err
	}
	account, err := users.ByID(r.Context(), d.DB.Read(), p.UserID)
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, struct {
		Version                int64 `json:"version"`
		PasswordEnvelope       Bytes `json:"password_envelope"`
		AccountPrivateEnvelope Bytes `json:"account_private_envelope"`
	}{account.VaultVersion, account.Password.Envelope, account.AccountPrivate})
}
