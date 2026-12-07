package offsite

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/tayfunerbilen/servera/internal/ids"
)

type sftpStore struct {
	ssh    *ssh.Client
	client *sftp.Client
	root   string
}

func openSFTP(ctx context.Context, c SFTPConfig, prefix string) (*sftpStore, error) {
	var auth []ssh.AuthMethod
	if c.PrivateKey != "" {
		signer, err := ssh.ParsePrivateKey([]byte(c.PrivateKey))
		if err != nil {
			return nil, fmt.Errorf("sftp private key: %w", err)
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if c.Password != "" {
		auth = append(auth, ssh.Password(c.Password))
	}
	hostKeyCallback := ssh.InsecureIgnoreHostKey() //nolint:gosec // only when explicitly requested
	if !c.InsecureIgnoreHostKey {
		cb, err := pinnedHostKey(c.HostKey)
		if err != nil {
			return nil, err
		}
		hostKeyCallback = cb
	}
	port := c.Port
	if port == 0 {
		port = 22
	}
	cfg := &ssh.ClientConfig{User: c.User, Auth: auth, HostKeyCallback: hostKeyCallback, Timeout: 20 * time.Second}
	addr := net.JoinHostPort(c.Host, strconv.Itoa(port))
	d := net.Dialer{Timeout: 20 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("connect %s: %w", addr, err)
	}
	sc, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("ssh %s: %w", addr, err)
	}
	client := ssh.NewClient(sc, chans, reqs)
	sf, err := sftp.NewClient(client, sftp.UseConcurrentWrites(true))
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("sftp %s: %w", addr, err)
	}
	return &sftpStore{ssh: client, client: sf, root: strings.TrimSuffix(prefix, "/")}, nil
}

// pinnedHostKey accepts only the given key (one or more lines in authorized_keys or
// known_hosts format, e.g. the output of ssh-keyscan).
func pinnedHostKey(keys string) (ssh.HostKeyCallback, error) {
	var allowed []ssh.PublicKey
	for _, line := range strings.Split(keys, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		// known_hosts lines start with the host name; skip it.
		if len(fields) >= 3 && !strings.HasPrefix(fields[0], "ssh-") && !strings.HasPrefix(fields[0], "ecdsa-") {
			line = strings.Join(fields[1:], " ")
		}
		k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil {
			return nil, fmt.Errorf("sftp host key: %w", err)
		}
		allowed = append(allowed, k)
	}
	if len(allowed) == 0 {
		return nil, errors.New("sftp host key is empty")
	}
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		for _, a := range allowed {
			if a.Type() == key.Type() && string(a.Marshal()) == string(key.Marshal()) {
				return nil
			}
		}
		return errors.New("sftp host key does not match the pinned key")
	}, nil
}

func (s *sftpStore) path(key string) string {
	if s.root == "" {
		return key
	}
	return path.Join(s.root, key)
}

func (s *sftpStore) Put(ctx context.Context, key string, r io.Reader) error {
	final := s.path(key)
	if err := s.client.MkdirAll(path.Dir(final)); err != nil {
		return fmt.Errorf("sftp mkdir: %w", err)
	}
	tmp := final + ".partial-" + ids.New().String()
	f, err := s.client.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_EXCL)
	if err != nil {
		return fmt.Errorf("sftp create: %w", err)
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			f.Close()
		case <-done:
		}
	}()
	_, err = f.ReadFrom(r)
	close(done)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = s.client.Remove(tmp)
		return fmt.Errorf("sftp write: %w", err)
	}
	// PosixRename replaces atomically where supported; fall back to remove + rename.
	if err := s.client.PosixRename(tmp, final); err != nil {
		_ = s.client.Remove(final)
		if err := s.client.Rename(tmp, final); err != nil {
			_ = s.client.Remove(tmp)
			return fmt.Errorf("sftp rename: %w", err)
		}
	}
	return nil
}

func (s *sftpStore) Get(_ context.Context, key string) (io.ReadCloser, error) {
	f, err := s.client.Open(s.path(key))
	if err != nil {
		return nil, fmt.Errorf("sftp open %s: %w", key, err)
	}
	return f, nil
}

func (s *sftpStore) Delete(_ context.Context, key string) error {
	err := s.client.Remove(s.path(key))
	if err != nil && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s *sftpStore) List(_ context.Context, prefix string) ([]string, error) {
	base := s.path(prefix)
	var out []string
	w := s.client.Walk(base)
	for w.Step() {
		if err := w.Err(); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, nil
			}
			return nil, err
		}
		if w.Stat().IsDir() || strings.Contains(path.Base(w.Path()), ".partial-") {
			continue
		}
		rel := strings.TrimPrefix(w.Path(), s.root)
		out = append(out, strings.TrimPrefix(rel, "/"))
	}
	return out, nil
}

func (s *sftpStore) Close() error {
	s.client.Close()
	return s.ssh.Close()
}
