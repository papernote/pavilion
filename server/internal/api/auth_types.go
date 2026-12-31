package api

import (
	"net/http"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/auth"
	"pavilion/server/internal/devices"
	"pavilion/server/internal/encryption"
	"pavilion/server/internal/users"
)

type kdfView struct {
	Alg  string `json:"alg"`
	M    int64  `json:"m"`
	T    int64  `json:"t"`
	P    int64  `json:"p"`
	Salt Bytes  `json:"salt"`
}

func newKDFView(k users.KDF) kdfView { return kdfView{k.Alg, k.M, k.T, k.P, k.Salt} }

func (k kdfView) kdf() users.KDF { return users.KDF{Alg: k.Alg, M: k.M, T: k.T, P: k.P, Salt: k.Salt} }

func deviceView(d devices.Device, currentID string) *externalDevice {
	v := newExternalDevice(d)
	v.Current = d.ID == currentID
	return v
}

type vaultView struct {
	Version                int64   `json:"version"`
	KDF                    kdfView `json:"kdf"`
	PasswordEnvelope       Bytes   `json:"password_envelope"`
	PasswordCheck          Bytes   `json:"password_check"`
	DeviceEnvelope         Bytes   `json:"device_envelope"`
	AccountPrivateEnvelope Bytes   `json:"account_private_envelope"`
}

type sessionView struct {
	User             users.User      `json:"user"`
	CSRFToken        string          `json:"csrf_token"`
	AccountPublicKey Bytes           `json:"account_public_key"`
	Device           *externalDevice `json:"device"`
	Vault            *vaultView      `json:"vault"`
}

func newSessionView(st auth.State) sessionView {
	v := sessionView{User: st.User, CSRFToken: st.CSRFToken, AccountPublicKey: st.AccountPublicKey}
	if st.Device != nil {
		v.Device = deviceView(*st.Device, st.Device.ID)
	}
	if st.Vault != nil {
		v.Vault = &vaultView{st.Vault.Version, newKDFView(st.Vault.KDF), st.Vault.PasswordEnvelope, st.Vault.PasswordCheck, st.Vault.DeviceEnvelope, st.Vault.AccountPrivate}
	}
	return v
}

type newDeviceInput struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	PublicKey Bytes  `json:"public_key"`
	Envelope  Bytes  `json:"envelope"`
}

func (d newDeviceInput) device() auth.Device {
	return auth.Device{ID: d.ID, Name: d.Name, PublicKey: d.PublicKey, Envelope: d.Envelope}
}

func (d newDeviceInput) check() error {
	return firstError(
		checkID("device/id", d.ID),
		checkName("device/name", d.Name),
		checkEnvelope("device/public_key", encryption.ValidPublicKey(d.PublicKey)),
		checkEnvelope("device/envelope", encryption.ValidHPKE(d.Envelope)),
	)
}

// deviceRegistration is how a browser or the CLI adds itself after opening the vault with the password.
type deviceRegistration struct {
	CurrentAuthKey Bytes          `json:"current_auth_key"`
	VaultVersion   int64          `json:"vault_version"`
	Device         newDeviceInput `json:"device"`
}

func (d *deviceRegistration) read(w http.ResponseWriter, r *http.Request) error {
	if err := DecodeJSON(w, r, d, DefaultBodyLimit); err != nil {
		return err
	}
	return firstError(checkKey("current_auth_key", d.CurrentAuthKey), d.Device.check())
}

// readAuthKey reads a body that holds nothing but the current password.
func readAuthKey(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	var in struct {
		CurrentAuthKey Bytes `json:"current_auth_key"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return nil, err
	}
	return in.CurrentAuthKey, checkKey("current_auth_key", in.CurrentAuthKey)
}

func checkName(field, name string) error {
	if !admin.ValidName(name) {
		return BadRequest(field + " must have 1 to 100 printable characters")
	}
	return nil
}

// checkKey is for 32-byte values that a client derives, such as the auth key.
func checkKey(field string, b []byte) error {
	if len(b) != encryption.KeyLen {
		return BadRequest(field + " must be 32 bytes")
	}
	return nil
}

func checkSealedKey(field string, b []byte) error {
	return checkEnvelope(field, encryption.ValidSymmetric(b, encryption.KeyLen))
}
