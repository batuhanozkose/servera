package offsite

import (
	"bytes"
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"
)

// Integration tests against real servers. scripts/test-offsite.sh starts them and sets:
//
//	OFFSITE_SFTP=host:port  (user servera, password servera)
//	OFFSITE_S3=host:port    (access key servera, secret servera-secret, bucket servera)
func targets(t *testing.T) map[string]Target {
	out := map[string]Target{}
	if addr := os.Getenv("OFFSITE_SFTP"); addr != "" {
		host, port, _ := strings.Cut(addr, ":")
		p := 22
		if port != "" {
			p = atoi(port)
		}
		out["sftp"] = Target{Type: "sftp", Prefix: "upload/servera-test", SFTP: &SFTPConfig{
			Host: host, Port: p, User: "servera", Password: "servera", InsecureIgnoreHostKey: true}}
	}
	if addr := os.Getenv("OFFSITE_S3"); addr != "" {
		out["s3"] = Target{Type: "s3", Prefix: "servera-test", S3: &S3Config{
			Endpoint: addr, Bucket: "servera", AccessKey: "servera", SecretKey: "servera-secret", Insecure: true, PathStyle: true}}
	}
	if len(out) == 0 {
		t.Skip("set OFFSITE_SFTP / OFFSITE_S3 (see scripts/test-offsite.sh)")
	}
	return out
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

func TestRoundTrip(t *testing.T) {
	identity, recipient, err := NewKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	payload := make([]byte, 5<<20+123) // > one multipart chunk boundary for SFTP writes
	_, _ = rand.Read(payload)
	for name, target := range targets(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			target.Recipient = recipient
			if err := target.Validate(); err != nil {
				t.Fatal(err)
			}
			st, err := Open(ctx, target)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			key := "backups/env/svc/test.dump.age"
			if _, err := Upload(ctx, st, recipient, key, bytes.NewReader(payload)); err != nil {
				t.Fatal(err)
			}
			// What is stored must not be the plaintext.
			rc, err := st.Get(ctx, key)
			if err != nil {
				t.Fatal(err)
			}
			head := make([]byte, 64)
			_, _ = rc.Read(head)
			rc.Close()
			if !bytes.HasPrefix(head, []byte("age-encryption.org/v1")) {
				t.Fatalf("object is not age-encrypted: %q", head[:20])
			}
			keys, err := st.List(ctx, "backups")
			if err != nil || len(keys) != 1 || keys[0] != key {
				t.Fatalf("list: %v %v", keys, err)
			}
			var out bytes.Buffer
			if _, err := Download(ctx, st, identity, key, &out); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out.Bytes(), payload) {
				t.Fatal("downloaded data differs")
			}
			otherIdentity, _, _ := NewKeyPair()
			if _, err := Download(ctx, st, otherIdentity, key, &bytes.Buffer{}); err == nil {
				t.Fatal("decryption with another key must fail")
			}
			if err := st.Delete(ctx, key); err != nil {
				t.Fatal(err)
			}
			if keys, _ := st.List(ctx, "backups"); len(keys) != 0 {
				t.Fatalf("object not deleted: %v", keys)
			}
		})
	}
}
