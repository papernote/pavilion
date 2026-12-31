package api

import (
	"encoding/json/jsontext"
	"net/http"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/auth"
	"pavilion/server/internal/encryption"
)

const (
	accountEvents = 200

	// publicBodyLimit bounds what a request without a session can make the server hold.
	publicBodyLimit = 16 << 10
)

func (a *authHandlers) prelogin(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Username string `json:"username"`
	}
	if err := DecodeJSON(w, r, &in, publicBodyLimit); err != nil {
		return err
	}
	kdf, err := a.auth.Prelogin(r.Context(), in.Username, a.client(r))
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, struct {
		KDF kdfView `json:"kdf"`
	}{newKDFView(kdf)})
}

func (a *authHandlers) register(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		UserID                 string         `json:"user_id"`
		Username               string         `json:"username"`
		SetupToken             string         `json:"setup_token"`
		Invite                 string         `json:"invite"`
		KDF                    kdfView        `json:"kdf"`
		AuthKey                Bytes          `json:"auth_key"`
		VaultPasswordEnvelope  Bytes          `json:"vault_password_envelope"`
		VaultRecoveryEnvelope  Bytes          `json:"vault_recovery_envelope"`
		RecoveryAuth           Bytes          `json:"recovery_auth"`
		AccountPublicKey       Bytes          `json:"account_public_key"`
		AccountPrivateEnvelope Bytes          `json:"account_private_envelope"`
		Device                 newDeviceInput `json:"device"`
	}
	if err := DecodeJSON(w, r, &in, publicBodyLimit); err != nil {
		return err
	}
	if err := firstError(
		checkID("user_id", in.UserID),
		checkEnvelope("kdf", in.KDF.kdf().Validate()),
		checkKey("auth_key", in.AuthKey),
		checkSealedKey("vault_password_envelope", in.VaultPasswordEnvelope),
		checkSealedKey("vault_recovery_envelope", in.VaultRecoveryEnvelope),
		checkKey("recovery_auth", in.RecoveryAuth),
		checkEnvelope("account_public_key", encryption.ValidPublicKey(in.AccountPublicKey)),
		checkEnvelope("account_private_envelope", encryption.ValidPrivateKey(in.AccountPrivateEnvelope)),
		in.Device.check(),
	); err != nil {
		return err
	}
	g, err := a.auth.Register(r.Context(), auth.Registration{
		UserID: in.UserID, Username: in.Username, SetupToken: in.SetupToken, Invite: in.Invite, KDF: in.KDF.kdf(), AuthKey: in.AuthKey,
		PasswordEnvelope: in.VaultPasswordEnvelope, RecoveryEnvelope: in.VaultRecoveryEnvelope, RecoveryAuth: in.RecoveryAuth,
		AccountPublicKey: in.AccountPublicKey, AccountPrivate: in.AccountPrivateEnvelope, Device: in.Device.device(),
	}, a.client(r))
	if err != nil {
		return err
	}
	return a.grant(w, r, g)
}

func (a *authHandlers) login(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Username string `json:"username"`
		AuthKey  Bytes  `json:"auth_key"`
		TOTPCode string `json:"totp_code"`
	}
	if err := DecodeJSON(w, r, &in, publicBodyLimit); err != nil {
		return err
	}
	if err := checkKey("auth_key", in.AuthKey); err != nil {
		return err
	}
	g, err := a.auth.Login(r.Context(), in.Username, in.AuthKey, in.TOTPCode, a.client(r))
	if err != nil {
		return err
	}
	return a.grant(w, r, g)
}

func (a *authHandlers) logout(w http.ResponseWriter, r *http.Request) error {
	if err := a.auth.Logout(r.Context(), caller(r), ClientIP(r)); err != nil {
		return err
	}
	setCookie(w, sessionCookie, "", 0)
	return noContent(w, nil)
}

type challengeView struct {
	ChallengeID string         `json:"challenge_id"`
	Options     jsontext.Value `json:"options"`
}

func (a *authHandlers) passkeyLoginBegin(w http.ResponseWriter, r *http.Request) error {
	id, options, err := a.auth.BeginPasskeyLogin(ClientIP(r))
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, challengeView{id, jsontext.Value(options)})
}

func (a *authHandlers) passkeyLoginFinish(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		ChallengeID string         `json:"challenge_id"`
		Credential  jsontext.Value `json:"credential"`
	}
	if err := DecodeJSON(w, r, &in, publicBodyLimit); err != nil {
		return err
	}
	g, err := a.auth.FinishPasskeyLogin(r.Context(), in.ChallengeID, in.Credential, a.client(r))
	if err != nil {
		return err
	}
	return a.grant(w, r, g)
}

func (a *authHandlers) recoveryStart(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Username     string `json:"username"`
		RecoveryAuth Bytes  `json:"recovery_auth"`
	}
	if err := DecodeJSON(w, r, &in, publicBodyLimit); err != nil {
		return err
	}
	if err := checkKey("recovery_auth", in.RecoveryAuth); err != nil {
		return err
	}
	out, err := a.auth.StartRecovery(r.Context(), in.Username, in.RecoveryAuth, a.client(r))
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, struct {
		RecoveryToken          string `json:"recovery_token"`
		UserID                 string `json:"user_id"`
		VaultVersion           int64  `json:"vault_version"`
		VaultRecoveryEnvelope  Bytes  `json:"vault_recovery_envelope"`
		AccountPublicKey       Bytes  `json:"account_public_key"`
		AccountPrivateEnvelope Bytes  `json:"account_private_envelope"`
	}{out.Token, out.UserID, out.VaultVersion, out.Envelope, out.AccountPublicKey, out.AccountPrivate})
}

func (a *authHandlers) recoveryFinish(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		RecoveryToken         string         `json:"recovery_token"`
		VaultVersion          int64          `json:"vault_version"`
		KDF                   kdfView        `json:"kdf"`
		AuthKey               Bytes          `json:"auth_key"`
		VaultPasswordEnvelope Bytes          `json:"vault_password_envelope"`
		VaultRecoveryEnvelope Bytes          `json:"vault_recovery_envelope"`
		RecoveryAuth          Bytes          `json:"recovery_auth"`
		Device                newDeviceInput `json:"device"`
	}
	if err := DecodeJSON(w, r, &in, publicBodyLimit); err != nil {
		return err
	}
	if err := firstError(
		checkEnvelope("kdf", in.KDF.kdf().Validate()),
		checkKey("auth_key", in.AuthKey),
		checkSealedKey("vault_password_envelope", in.VaultPasswordEnvelope),
		checkSealedKey("vault_recovery_envelope", in.VaultRecoveryEnvelope),
		checkKey("recovery_auth", in.RecoveryAuth),
		in.Device.check(),
	); err != nil {
		return err
	}
	g, err := a.auth.FinishRecovery(r.Context(), auth.RecoveryFinish{
		Token: in.RecoveryToken, VaultVersion: in.VaultVersion, KDF: in.KDF.kdf(), AuthKey: in.AuthKey,
		PasswordEnvelope: in.VaultPasswordEnvelope, RecoveryEnvelope: in.VaultRecoveryEnvelope, RecoveryAuth: in.RecoveryAuth,
		Device: in.Device.device(),
	}, a.client(r))
	if err != nil {
		return err
	}
	return a.grant(w, r, g)
}

func (a *authHandlers) changePassword(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		CurrentAuthKey        Bytes   `json:"current_auth_key"`
		VaultVersion          int64   `json:"vault_version"`
		KDF                   kdfView `json:"kdf"`
		AuthKey               Bytes   `json:"auth_key"`
		VaultPasswordEnvelope Bytes   `json:"vault_password_envelope"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	if err := firstError(
		checkKey("current_auth_key", in.CurrentAuthKey),
		checkEnvelope("kdf", in.KDF.kdf().Validate()),
		checkKey("auth_key", in.AuthKey),
		checkSealedKey("vault_password_envelope", in.VaultPasswordEnvelope),
	); err != nil {
		return err
	}
	if err := a.auth.ChangePassword(r.Context(), caller(r), auth.PasswordChange{
		CurrentAuthKey: in.CurrentAuthKey, VaultVersion: in.VaultVersion, KDF: in.KDF.kdf(), AuthKey: in.AuthKey, Envelope: in.VaultPasswordEnvelope,
	}, ClientIP(r)); err != nil {
		return err
	}
	return noContent(w, nil)
}

func (a *authHandlers) changeRecovery(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		CurrentAuthKey        Bytes `json:"current_auth_key"`
		VaultVersion          int64 `json:"vault_version"`
		VaultRecoveryEnvelope Bytes `json:"vault_recovery_envelope"`
		RecoveryAuth          Bytes `json:"recovery_auth"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	if err := firstError(
		checkKey("current_auth_key", in.CurrentAuthKey),
		checkSealedKey("vault_recovery_envelope", in.VaultRecoveryEnvelope),
		checkKey("recovery_auth", in.RecoveryAuth),
	); err != nil {
		return err
	}
	if err := a.auth.ChangeRecovery(r.Context(), caller(r), auth.RecoveryChange{
		CurrentAuthKey: in.CurrentAuthKey, VaultVersion: in.VaultVersion, Envelope: in.VaultRecoveryEnvelope, RecoveryAuth: in.RecoveryAuth,
	}, ClientIP(r)); err != nil {
		return err
	}
	return noContent(w, nil)
}

func (a *authHandlers) sessions(w http.ResponseWriter, r *http.Request) error {
	list, err := a.auth.Sessions(r.Context(), caller(r))
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, struct {
		Sessions []auth.Session `json:"sessions"`
	}{list})
}

func (a *authHandlers) revokeSession(w http.ResponseWriter, r *http.Request) error {
	p, id := caller(r), r.PathValue("id")
	if err := a.auth.RevokeSession(r.Context(), p, id, ClientIP(r)); err != nil {
		return err
	}
	if id == p.SessionID {
		setCookie(w, sessionCookie, "", 0)
	}
	return noContent(w, nil)
}

func (a *authHandlers) events(w http.ResponseWriter, r *http.Request) error {
	list, err := admin.Events(r.Context(), a.db, caller(r).UserID, 0, accountEvents)
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, struct {
		Events []admin.EventEntry `json:"events"`
	}{list})
}

func (a *authHandlers) passkeys(w http.ResponseWriter, r *http.Request) error {
	list, err := a.auth.Passkeys(r.Context(), caller(r).UserID)
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, struct {
		Passkeys []auth.Passkey `json:"passkeys"`
	}{list})
}

func (a *authHandlers) passkeyBegin(w http.ResponseWriter, r *http.Request) error {
	authKey, err := readAuthKey(w, r)
	if err != nil {
		return err
	}
	id, options, err := a.auth.BeginPasskeyRegistration(r.Context(), caller(r), authKey, ClientIP(r))
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, challengeView{id, jsontext.Value(options)})
}

func (a *authHandlers) passkeyFinish(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		ChallengeID string         `json:"challenge_id"`
		Name        string         `json:"name"`
		Credential  jsontext.Value `json:"credential"`
	}
	// Passkeys do not count against the quota, so their size is bounded here.
	if err := DecodeJSON(w, r, &in, publicBodyLimit); err != nil {
		return err
	}
	if err := checkName("name", in.Name); err != nil {
		return err
	}
	passkey, err := a.auth.FinishPasskeyRegistration(r.Context(), caller(r), in.ChallengeID, in.Name, in.Credential, ClientIP(r))
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusCreated, passkey)
}

func (a *authHandlers) removePasskey(w http.ResponseWriter, r *http.Request) error {
	if err := a.auth.RemovePasskey(r.Context(), caller(r), r.PathValue("id"), ClientIP(r)); err != nil {
		return err
	}
	return noContent(w, nil)
}
