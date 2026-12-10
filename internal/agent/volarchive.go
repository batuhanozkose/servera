package agent

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Volume backups (ADR 0035): the archiver and extractor run as `servera-agent volume-archive` and
// `volume-extract` in a helper container that mounts the volume, and stream a gzip'd tar through
// stdout and stdin to the agent.

// ArchiveSummary is what the archiver reports on stderr, on its last line, after the archive.
type ArchiveSummary struct {
	Files   int      `json:"files"`
	Bytes   int64    `json:"bytes"` // of file contents, before compression
	Skipped int      `json:"skipped"`
	Changed []string `json:"changed"` // files whose size or time changed while they were read
}

// summaryPrefix marks the summary line among anything else on stderr.
const summaryPrefix = "SERVERA-ARCHIVE "

// VolumeArchiveMain writes dir as a gzip'd tar to out: regular files, directories and symlinks, with
// owners, modes and times; sockets, devices and pipes are skipped. It reports on errOut.
func VolumeArchiveMain(dir string, out, errOut io.Writer) error {
	sum, err := archiveDir(dir, out)
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(sum)
	_, err = fmt.Fprintf(errOut, "%s%s\n", summaryPrefix, raw)
	return err
}

func archiveDir(dir string, out io.Writer) (*ArchiveSummary, error) {
	gz, _ := gzip.NewWriterLevel(out, gzip.BestSpeed)
	tw := tar.NewWriter(gz)
	sum := &ArchiveSummary{Changed: []string{}}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if rel == "." {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // removed while walking: it is not part of this backup
			}
			return err
		}
		mode := info.Mode()
		if !mode.IsRegular() && !mode.IsDir() && mode&fs.ModeSymlink == 0 {
			sum.Skipped++
			return nil
		}
		link := ""
		if mode&fs.ModeSymlink != 0 {
			if link, err = os.Readlink(p); err != nil {
				return err
			}
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if mode.IsDir() {
			hdr.Name += "/"
		}
		hdr.Uname, hdr.Gname = "", "" // ids are what a volume keeps; names belong to an image
		if !mode.IsRegular() {
			return tw.WriteHeader(hdr)
		}
		f, err := os.Open(p)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		defer f.Close()
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		// The header promised hdr.Size bytes: a file that grew is cut there, one that shrank is padded,
		// and either is reported as changed.
		n, err := io.Copy(tw, io.LimitReader(f, hdr.Size))
		if err != nil {
			return err
		}
		if n < hdr.Size {
			if _, err := io.CopyN(tw, zeroReader{}, hdr.Size-n); err != nil {
				return err
			}
		}
		sum.Files++
		sum.Bytes += hdr.Size
		if after, err := os.Lstat(p); err != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) || n < hdr.Size {
			sum.Changed = append(sum.Changed, hdr.Name)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	sort.Strings(sum.Changed)
	return sum, nil
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// parseArchiveSummary finds the archiver's summary in what it wrote to stderr.
func parseArchiveSummary(stderr string) (*ArchiveSummary, error) {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if rest, ok := strings.CutPrefix(lines[i], summaryPrefix); ok {
			var s ArchiveSummary
			return &s, json.Unmarshal([]byte(rest), &s)
		}
	}
	return nil, fmt.Errorf("the archiver did not finish: %s", strings.TrimSpace(stderr))
}

// VolumeExtractMain empties dir and extracts a gzip'd tar from in into it, keeping owners, modes and
// times. Names must stay inside dir: absolute names, ".." and writing through a symlink are refused,
// and symlinks are made last, so none can redirect a later entry.
func VolumeExtractMain(dir string, in io.Reader) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	gz, err := gzip.NewReader(in)
	if err != nil {
		return fmt.Errorf("not a volume backup: %w", err)
	}
	tr := tar.NewReader(gz)
	type later struct {
		hdr  *tar.Header
		dest string
	}
	var links []later
	var dirs []later
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		dest, err := safeJoin(dir, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dest, 0o700); err != nil {
				return err
			}
			dirs = append(dirs, later{hdr, dest})
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
			applyMeta(dest, hdr)
		case tar.TypeSymlink:
			links = append(links, later{hdr, dest})
		default:
			// Nothing else is archived (ADR 0035); an entry of another kind is not ours.
			return fmt.Errorf("unexpected entry %q in the backup", hdr.Name)
		}
	}
	for _, l := range links {
		if err := os.MkdirAll(filepath.Dir(l.dest), 0o755); err != nil {
			return err
		}
		if err := os.Symlink(l.hdr.Linkname, l.dest); err != nil {
			return err
		}
		_ = os.Lchown(l.dest, l.hdr.Uid, l.hdr.Gid)
	}
	// Directories last, deepest first: writing their files changed their times.
	for i := len(dirs) - 1; i >= 0; i-- {
		applyMeta(dirs[i].dest, dirs[i].hdr)
	}
	return nil
}

// safeJoin places an archive name inside dir, refusing names that leave it, and refusing a path
// through a symlink already extracted (symlinks come last, so there are none, but a crafted archive
// may try).
func safeJoin(dir, name string) (string, error) {
	clean := path.Clean("/" + name)
	if strings.HasPrefix(name, "/") || clean == "/" || strings.Contains("/"+name+"/", "/../") {
		return "", fmt.Errorf("refusing %q: it would be written outside the volume", name)
	}
	dest := filepath.Join(dir, filepath.FromSlash(clean))
	for p := filepath.Dir(dest); len(p) > len(dir); p = filepath.Dir(p) {
		if fi, err := os.Lstat(p); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing %q: it goes through a symlink", name)
		}
	}
	return dest, nil
}

func applyMeta(p string, hdr *tar.Header) {
	_ = os.Lchown(p, hdr.Uid, hdr.Gid)
	_ = os.Chmod(p, hdr.FileInfo().Mode()&(fs.ModePerm|fs.ModeSetuid|fs.ModeSetgid|fs.ModeSticky))
	mt := hdr.ModTime
	if mt.IsZero() {
		mt = time.Now()
	}
	_ = os.Chtimes(p, mt, mt)
}
