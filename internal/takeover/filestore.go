package takeover

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
)

// FileStore keeps acceptor state and gate epochs in a directory, one file per register. A write is
// on disk before it returns: written to a temporary file, synced, renamed over the old one, and the
// directory synced, so a power cut leaves either the old state or the new one, never a torn or
// lost one. An acceptor that answered must not forget it after a restart (ADR 0033).
type FileStore struct {
	dir string
	mu  sync.Mutex
}

// NewFileStore uses dir, creating it.
func NewFileStore(dir string) (*FileStore, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &FileStore{dir: dir}, nil
}

// fileName turns a key into a file name that cannot leave the directory.
func (s *FileStore) fileName(kind, key string) string {
	return filepath.Join(s.dir, kind+"-"+base64.RawURLEncoding.EncodeToString([]byte(key))+".json")
}

func (s *FileStore) Load(key string) (AcceptorState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var st AcceptorState
	raw, err := os.ReadFile(s.fileName("acceptor", key))
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		// Never answer from a state that cannot be read: a voter that does not answer is safe, one
		// that forgot what it promised is not.
		return st, fmt.Errorf("acceptor state of %s: %w", key, err)
	}
	return st, nil
}

func (s *FileStore) Save(key string, st AcceptorState) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(s.fileName("acceptor", key), raw)
}

// Epoch is the gate epoch kept for key (1 when none was kept).
func (s *FileStore) Epoch(key string) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(s.fileName("gate", key))
	if errors.Is(err, os.ErrNotExist) {
		return 1, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(string(raw), 10, 64)
}

// SaveEpoch keeps the gate epoch for key.
func (s *FileStore) SaveEpoch(key string, epoch uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(s.fileName("gate", key), []byte(strconv.FormatUint(epoch, 10)))
}

// Forget removes everything kept for key (the database is gone, or a new generation replaced the
// register).
func (s *FileStore) Forget(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, kind := range []string{"acceptor", "gate"} {
		if err := os.Remove(s.fileName(kind, key)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return syncDir(s.dir)
}

func (s *FileStore) write(path string, raw []byte) error {
	tmp, err := os.CreateTemp(s.dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	return syncDir(s.dir)
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
