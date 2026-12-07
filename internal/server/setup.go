package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// setupTokenFile is where a generated setup token is kept, relative to the data directory.
const setupTokenFile = "setup-token"

// initSetupToken decides the token that POST /setup requires. A configured token
// (SERVERA_SETUP_TOKEN, written by the installer) wins; otherwise, while no user exists, a
// token is generated once and kept in the data directory so restarts do not change it.
func (s *Server) initSetupToken(ctx context.Context) error {
	if s.cfg.SetupToken != "" {
		s.setupToken = s.cfg.SetupToken
		return nil
	}
	n, err := s.store.CountUsers(ctx)
	if err != nil {
		return err
	}
	path := filepath.Join(s.cfg.DataDir, setupTokenFile)
	if n > 0 {
		_ = os.Remove(path)
		return nil
	}
	if b, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(b))) >= 32 {
		s.setupToken = strings.TrimSpace(string(b))
	} else {
		buf := make([]byte, 16)
		if _, err := rand.Read(buf); err != nil {
			return err
		}
		s.setupToken = hex.EncodeToString(buf)
		if err := os.MkdirAll(s.cfg.DataDir, 0o700); err != nil {
			return fmt.Errorf("setup token: %w", err)
		}
		if err := os.WriteFile(path, []byte(s.setupToken+"\n"), 0o600); err != nil {
			return fmt.Errorf("setup token: %w", err)
		}
	}
	s.log.Warn("no owner account yet: create it in the dashboard with the setup token stored in " + path)
	return nil
}

// validSetupToken compares in constant time. With no token decided (Run has not started),
// setup is refused.
func (s *Server) validSetupToken(tok string) bool {
	want := s.setupToken
	return want != "" && subtle.ConstantTimeCompare([]byte(strings.TrimSpace(tok)), []byte(want)) == 1
}

// clearSetupToken forgets a generated token once the owner exists.
func (s *Server) clearSetupToken() {
	_ = os.Remove(filepath.Join(s.cfg.DataDir, setupTokenFile))
}
