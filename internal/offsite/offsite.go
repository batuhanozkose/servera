// Package offsite stores backups outside the node: on an SFTP server (e.g. a Hetzner
// Storage Box) or in S3-compatible object storage. Everything is encrypted on the node
// with age before it leaves, so the storage provider only ever sees ciphertext.
package offsite

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"filippo.io/age"
)

// Target describes where backups go. Secrets are included; it travels only between
// the control plane and agents and is stored encrypted.
type Target struct {
	Type   string      `json:"type"` // sftp | s3
	SFTP   *SFTPConfig `json:"sftp,omitempty"`
	S3     *S3Config   `json:"s3,omitempty"`
	Prefix string      `json:"prefix,omitempty"` // path/key prefix inside the target
	// Recipient is the age public key backups are encrypted to. The matching identity
	// (private key) is only needed to restore.
	Recipient string `json:"recipient"`
}

type SFTPConfig struct {
	Host       string `json:"host"`
	Port       int    `json:"port"`
	User       string `json:"user"`
	Password   string `json:"password,omitempty"`
	PrivateKey string `json:"privateKey,omitempty"` // PEM / OpenSSH
	// HostKey pins the server's public key (authorized_keys format). Required unless
	// InsecureIgnoreHostKey is set (only for local testing).
	HostKey               string `json:"hostKey,omitempty"`
	InsecureIgnoreHostKey bool   `json:"insecureIgnoreHostKey,omitempty"`
}

type S3Config struct {
	Endpoint  string `json:"endpoint"` // host[:port], no scheme
	Region    string `json:"region,omitempty"`
	Bucket    string `json:"bucket"`
	AccessKey string `json:"accessKey"`
	SecretKey string `json:"secretKey"`
	Insecure  bool   `json:"insecure,omitempty"` // plain HTTP, local testing only
	PathStyle bool   `json:"pathStyle,omitempty"`
}

// Store is a minimal object store.
type Store interface {
	// Put writes an object atomically: readers never see a partial object.
	Put(ctx context.Context, key string, r io.Reader) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
	// List returns object keys under prefix (recursively).
	List(ctx context.Context, prefix string) ([]string, error)
	Close() error
}

// Open connects to the target.
func Open(ctx context.Context, t Target) (Store, error) {
	switch t.Type {
	case "sftp":
		if t.SFTP == nil {
			return nil, errors.New("sftp settings missing")
		}
		return openSFTP(ctx, *t.SFTP, t.Prefix)
	case "s3":
		if t.S3 == nil {
			return nil, errors.New("s3 settings missing")
		}
		return openS3(*t.S3, t.Prefix)
	}
	return nil, fmt.Errorf("unknown backup target type %q", t.Type)
}

// Validate checks a target for obvious mistakes before it is saved.
func (t Target) Validate() error {
	switch t.Type {
	case "sftp":
		c := t.SFTP
		if c == nil || c.Host == "" || c.User == "" || (c.Password == "" && c.PrivateKey == "") {
			return errors.New("sftp needs host, user and a password or private key")
		}
		if c.HostKey == "" && !c.InsecureIgnoreHostKey {
			return errors.New("sftp needs the server's host key (ssh-keyscan -p PORT HOST) to prevent man-in-the-middle attacks")
		}
	case "s3":
		c := t.S3
		if c == nil || c.Endpoint == "" || c.Bucket == "" || c.AccessKey == "" || c.SecretKey == "" {
			return errors.New("s3 needs endpoint, bucket, access key and secret key")
		}
		if strings.Contains(c.Endpoint, "://") {
			return errors.New("s3 endpoint must be host[:port] without a scheme")
		}
	default:
		return fmt.Errorf("unknown backup target type %q", t.Type)
	}
	if strings.Contains(t.Prefix, "..") {
		return errors.New("prefix must not contain ..")
	}
	return nil
}

// Upload encrypts r to the target's recipient and stores it under key.
func Upload(ctx context.Context, st Store, recipient, key string, r io.Reader) (int64, error) {
	rcpt, err := age.ParseX25519Recipient(recipient)
	if err != nil {
		return 0, fmt.Errorf("backup encryption key: %w", err)
	}
	pr, pw := io.Pipe()
	var n int64
	go func() {
		enc, err := age.Encrypt(pw, rcpt)
		if err == nil {
			n, err = io.Copy(enc, r)
			if cerr := enc.Close(); err == nil {
				err = cerr
			}
		}
		pw.CloseWithError(err)
	}()
	err = st.Put(ctx, key, pr)
	_ = pr.CloseWithError(err)
	return n, err
}

// Download decrypts the object at key into w.
func Download(ctx context.Context, st Store, identity, key string, w io.Writer) (int64, error) {
	id, err := age.ParseX25519Identity(identity)
	if err != nil {
		return 0, fmt.Errorf("backup recovery key: %w", err)
	}
	rc, err := st.Get(ctx, key)
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	dec, err := age.Decrypt(rc, id)
	if err != nil {
		return 0, fmt.Errorf("decrypt %s: %w", key, err)
	}
	return io.Copy(w, dec)
}

// NewKeyPair returns a fresh age identity and its recipient.
func NewKeyPair() (identity, recipient string, err error) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		return "", "", err
	}
	return id.String(), id.Recipient().String(), nil
}

func join(prefix, key string) string {
	return strings.TrimPrefix(path.Join("/", prefix, key), "/")
}
