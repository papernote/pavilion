package api

import (
	"slices"

	"pavilion/cli/internal/crypto"
)

// Bytes is base64url without padding in JSON.
type Bytes []byte

func (b Bytes) MarshalText() ([]byte, error) { return []byte(crypto.EncodeBase64(b)), nil }

func (b *Bytes) UnmarshalText(text []byte) error {
	out, err := crypto.DecodeBase64(string(text))
	*b = out
	return err
}

const (
	KindFile   = "file"
	KindFolder = "folder"

	ScopeFilesRead    = "files:read"
	ScopeFilesWrite   = "files:write"
	ScopeFilesDelete  = "files:delete"
	ScopeFoldersWrite = "folders:write"
)

type User struct {
	ID         crypto.ID `json:"id"`
	Username   string    `json:"username"`
	QuotaBytes int64     `json:"quota_bytes"`
	UsedBytes  int64     `json:"used_bytes"`
}

type Device struct {
	ID        crypto.ID `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	PublicKey Bytes     `json:"public_key"`
}

// KDF holds the parameters that turn the password into keys.
type KDF struct {
	Alg  string `json:"alg"`
	M    uint32 `json:"m"`
	T    uint32 `json:"t"`
	P    uint32 `json:"p"`
	Salt Bytes  `json:"salt"`
}

// SealedVault is what the server hands out after the password was proven.
type SealedVault struct {
	Version                uint64 `json:"version"`
	PasswordEnvelope       Bytes  `json:"password_envelope"`
	AccountPrivateEnvelope Bytes  `json:"account_private_envelope"`
}

type Vault struct {
	Version                uint64 `json:"version"`
	DeviceEnvelope         Bytes  `json:"device_envelope"`
	AccountPrivateEnvelope Bytes  `json:"account_private_envelope"`
}

type Me struct {
	User             User     `json:"user"`
	AccountPublicKey Bytes    `json:"account_public_key"`
	KDF              KDF      `json:"kdf"`
	Scopes           []string `json:"scopes"`
	Device           *Device  `json:"device"`
	Vault            *Vault   `json:"vault"`
}

func (m *Me) HasScope(scope string) bool { return slices.Contains(m.Scopes, scope) }

// Ready reports whether the token has a device that can open the vault.
func (m *Me) Ready() bool { return m.Device != nil && m.Vault != nil }

type Content struct {
	ID               crypto.ID `json:"id"`
	EncryptedSize    int64     `json:"encrypted_size"`
	ChunkSize        uint32    `json:"chunk_size"`
	ChunkCount       uint32    `json:"chunk_count"`
	KeyEnvelope      Bytes     `json:"key_envelope"`
	ManifestEnvelope Bytes     `json:"manifest_envelope"`
}

type Node struct {
	ID           crypto.ID  `json:"id"`
	ParentID     *crypto.ID `json:"parent_id"`
	Kind         string     `json:"kind"`
	KeyEnvelope  Bytes      `json:"key_envelope"`
	MetaEnvelope Bytes      `json:"meta_envelope"`
	Content      *Content   `json:"content"`
	Starred      bool       `json:"starred"`
	Revision     int64      `json:"revision"`
	CreatedAt    int64      `json:"created_at"`
	UpdatedAt    int64      `json:"updated_at"`
	TrashedAt    *int64     `json:"trashed_at"`
}

type NewDevice struct {
	ID        crypto.ID `json:"id"`
	Name      string    `json:"name"`
	PublicKey Bytes     `json:"public_key"`
	Envelope  Bytes     `json:"envelope"`
}

type DeviceRegistration struct {
	CurrentAuthKey Bytes     `json:"current_auth_key"`
	VaultVersion   uint64    `json:"vault_version"`
	Device         NewDevice `json:"device"`
}

type NewFolder struct {
	ID           crypto.ID  `json:"id"`
	ParentID     *crypto.ID `json:"parent_id"`
	VaultVersion uint64     `json:"vault_version"`
	KeyEnvelope  Bytes      `json:"key_envelope"`
	MetaEnvelope Bytes      `json:"meta_envelope"`
}

type NewCopy struct {
	ID                 crypto.ID  `json:"id"`
	ParentID           *crypto.ID `json:"parent_id"`
	ContentID          crypto.ID  `json:"content_id"`
	VaultVersion       uint64     `json:"vault_version"`
	KeyEnvelope        Bytes      `json:"key_envelope"`
	MetaEnvelope       Bytes      `json:"meta_envelope"`
	ContentKeyEnvelope Bytes      `json:"content_key_envelope"`
}

type NewUpload struct {
	ContentID     crypto.ID  `json:"content_id"`
	NodeID        crypto.ID  `json:"node_id"`
	ParentID      *crypto.ID `json:"parent_id"`
	ChunkSize     uint32     `json:"chunk_size"`
	ChunkCount    uint32     `json:"chunk_count"`
	EncryptedSize int64      `json:"encrypted_size"`
}

type Upload struct {
	NewUpload
	Received  []uint32 `json:"received"`
	ExpiresAt int64    `json:"expires_at"`
}

type Commit struct {
	RecordsRoot        Bytes  `json:"records_root"`
	KeyEnvelope        Bytes  `json:"key_envelope,omitempty"`
	VaultVersion       uint64 `json:"vault_version,omitempty"`
	MetaEnvelope       Bytes  `json:"meta_envelope"`
	ContentKeyEnvelope Bytes  `json:"content_key_envelope"`
	ManifestEnvelope   Bytes  `json:"manifest_envelope"`
	Revision           int64  `json:"revision,omitempty"`
}
