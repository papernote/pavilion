// Package remote works with decrypted names and contents on top of the API client.
package remote

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
	"pavilion/cli/internal/store"
)

var (
	ErrKeyChanged     = errors.New("the server presented a different account key than the one pinned at login; this can mean an attack, so nothing was decrypted")
	ErrUnfinished     = errors.New("the login is not finished; run pavilion login to continue")
	ErrVaultChanged   = errors.New("the server presented a different vault key than at login; nothing was decrypted")
	ErrSourceChanged  = errors.New("the file changed while it was being read")
	ErrRemoteChanged  = errors.New("the remote file was changed by someone else in the meantime")
	ErrUploadIsActive = errors.New("another pavilion process is uploading this file")
)

// Session holds the unlocked vault.
type Session struct {
	Client *api.Client
	Me     *api.Me
	Dir    *store.Dir
	// Settle is how old a file must be before it is read, so that later writes get a new timestamp.
	Settle time.Duration
	Sleep  func(context.Context, time.Duration) error

	vaultVersion uint64
	wrapKey      crypto.Key
}

// CheckIdentity compares a server answer with what was stored at login.
func CheckIdentity(c *store.Credentials, me *api.Me) error {
	if me.User.ID != c.UserID {
		return errors.New("the server presented a different user than at login")
	}
	if string(me.AccountPublicKey) != string(c.AccountPublicKey) {
		return ErrKeyChanged
	}
	if me.Device == nil {
		return nil
	}
	key, err := crypto.ParsePrivateKey(c.DevicePrivateKey)
	if err != nil {
		return errors.New("the stored device key is damaged; run pavilion logout and log in again")
	}
	if me.Device.ID != c.DeviceID || string(me.Device.PublicKey) != string(key.Public().Bytes()) {
		return errors.New("the API token is bound to a different device; create a new token")
	}
	return nil
}

// openAccount proves the stored account key, which only the holder of the vault key can seal.
func openAccount(c *store.Credentials, vault crypto.Key, envelope []byte) (crypto.PrivateKey, error) {
	raw, err := crypto.Open(crypto.AccountWrapKey(vault), crypto.AccountKeyContext(c.UserID), envelope)
	if err != nil {
		return crypto.PrivateKey{}, fmt.Errorf("opening the account key: %w", err)
	}
	private, err := crypto.ParsePrivateKey(raw)
	if err != nil {
		return crypto.PrivateKey{}, fmt.Errorf("opening the account key: %w", err)
	}
	pinned, err := crypto.ParsePublicKey(c.AccountPublicKey)
	if err != nil {
		return crypto.PrivateKey{}, err
	}
	if !private.Public().Equal(pinned) {
		return crypto.PrivateKey{}, ErrKeyChanged
	}
	return private, nil
}

// Enrol registers this device by sealing the vault key to it.
func Enrol(ctx context.Context, client *api.Client, dir *store.Dir, c *store.Credentials, kdf api.KDF, password string) error {
	if kdf.Alg != "argon2id" {
		return fmt.Errorf("%w: unknown algorithm", crypto.ErrPasswordParams)
	}
	master, err := crypto.DeriveMaster(password, kdf.Salt, crypto.PasswordParams{Memory: kdf.M, Time: kdf.T, Parallelism: kdf.P})
	if err != nil {
		return err
	}
	authKey := crypto.AuthKey(master)
	sealed, err := client.UnlockVault(ctx, authKey)
	if err != nil {
		return err
	}
	// The same password still opens an older vault, which the server could send again.
	if sealed.Version < c.VaultVersion {
		return ErrVaultChanged
	}
	vault, err := crypto.OpenKey(crypto.PasswordWrapKey(master), crypto.VaultKeyPasswordContext(c.UserID, sealed.Version), sealed.PasswordEnvelope)
	if err != nil {
		return fmt.Errorf("opening the vault: %w", err)
	}
	account, err := openAccount(c, vault, sealed.AccountPrivateEnvelope)
	if err != nil {
		return err
	}
	deviceKey, err := crypto.ParsePrivateKey(c.DevicePrivateKey)
	if err != nil {
		return err
	}
	envelope, err := crypto.SealKeyTo(deviceKey.Public(), account, crypto.DeviceContext(c.UserID, c.DeviceID, sealed.Version), vault)
	if err != nil {
		return err
	}
	// Saved first, so that a lost answer still leaves a login that works.
	hash := sha256.Sum256(vault[:])
	c.VaultVersion, c.VaultKeyHash = sealed.Version, hash[:]
	if err := dir.SaveCredentials(c); err != nil {
		return err
	}
	return client.RegisterDevice(ctx, api.DeviceRegistration{
		CurrentAuthKey: authKey[:], VaultVersion: sealed.Version,
		Device: api.NewDevice{ID: c.DeviceID, Name: c.DeviceName, PublicKey: deviceKey.Public().Bytes(), Envelope: envelope},
	})
}

// Unlock opens the vault with the device key.
func Unlock(client *api.Client, dir *store.Dir, c *store.Credentials, me *api.Me) (*Session, error) {
	if err := CheckIdentity(c, me); err != nil {
		return nil, err
	}
	if c.VaultVersion == 0 || !me.Ready() {
		return nil, ErrUnfinished
	}
	// A rotation removes this device, so the version never changes for it.
	if me.Vault.Version != c.VaultVersion {
		return nil, ErrVaultChanged
	}
	deviceKey, err := crypto.ParsePrivateKey(c.DevicePrivateKey)
	if err != nil {
		return nil, err
	}
	account, err := crypto.ParsePublicKey(c.AccountPublicKey)
	if err != nil {
		return nil, err
	}
	ctx := crypto.DeviceContext(c.UserID, c.DeviceID, me.Vault.Version)
	vault, err := crypto.OpenKeyFrom(deviceKey, account, ctx, me.Vault.DeviceEnvelope)
	if err != nil {
		return nil, fmt.Errorf("opening the vault: %w", err)
	}
	// The account key alone proves nothing, because it stays the same when the vault key is replaced.
	if hash := sha256.Sum256(vault[:]); !bytes.Equal(hash[:], c.VaultKeyHash) {
		return nil, ErrVaultChanged
	}
	if _, err := openAccount(c, vault, me.Vault.AccountPrivateEnvelope); err != nil {
		return nil, err
	}
	return &Session{
		Client: client, Me: me, Dir: dir,
		Settle: time.Second, Sleep: api.Sleep,
		vaultVersion: me.Vault.Version, wrapKey: crypto.NodeWrapKey(vault),
	}, nil
}

// Open unlocks the vault of an existing login.
func Open(ctx context.Context, client *api.Client, dir *store.Dir, c *store.Credentials) (*Session, error) {
	me, err := client.Me(ctx)
	if err != nil {
		return nil, err
	}
	return Unlock(client, dir, c, me)
}
