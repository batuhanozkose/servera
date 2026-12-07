package agent

import (
	"archive/tar"
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Volume transfer protocol over a raw TCP connection on the mesh:
//
//	sender → "SERVERA-VOLUME/1 <token>\n" + tar stream + "\n" + "SHA256 <hex> <bytes>\n"
//	receiver → "OK <hex> <bytes>\n" (or "ERR <message>\n")
//
// The tar stream is extracted while it arrives and hashed at the same time; the receiver
// only reports OK when its hash matches the sender's. On a mismatch the receiver empties
// the target directory, so a half-written volume is never used.

const transferMagic = "SERVERA-VOLUME/1 "

type transferResult struct {
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// countingHashReader hashes and counts everything read through it.
type countingHashReader struct {
	r io.Reader
	h interface {
		io.Writer
		Sum([]byte) []byte
	}
	n int64
}

func (c *countingHashReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.h.Write(p[:n])
		c.n += int64(n)
	}
	return n, err
}

// VolumeReceiveMain accepts exactly one authenticated transfer and extracts it into dir.
func VolumeReceiveMain(ctx context.Context, listen, token, dir string, replace bool) error {
	if entries, _ := os.ReadDir(dir); len(entries) > 0 {
		if !replace {
			return errors.New("target volume is not empty")
		}
		// A stale copy from an earlier move; the current data is the one being sent.
		if err := emptyDir(dir); err != nil {
			return err
		}
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	defer ln.Close()
	if tl, ok := ln.(*net.TCPListener); ok {
		_ = tl.SetDeadline(time.Now().Add(10 * time.Minute))
	}
	for {
		conn, err := ln.Accept()
		if err != nil {
			return fmt.Errorf("no sender connected: %w", err)
		}
		br := bufio.NewReader(conn)
		_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		hello, err := br.ReadString('\n')
		got := strings.TrimSpace(strings.TrimPrefix(hello, transferMagic))
		if err != nil || !strings.HasPrefix(hello, transferMagic) || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			fmt.Fprint(conn, "ERR unauthorized\n")
			conn.Close()
			continue // ignore strangers, keep waiting for the real sender
		}
		_ = conn.SetReadDeadline(time.Time{})
		res, err := receiveTar(br, dir)
		if err != nil {
			_ = emptyDir(dir)
			fmt.Fprintf(conn, "ERR %s\n", err)
			conn.Close()
			return err
		}
		fmt.Fprintf(conn, "OK %s %d\n", res.SHA256, res.Bytes)
		conn.Close()
		out, _ := json.Marshal(res)
		fmt.Println(string(out))
		return nil
	}
}

func receiveTar(br *bufio.Reader, dir string) (*transferResult, error) {
	h := sha256.New()
	cr := &countingHashReader{r: br, h: h}
	tr := tar.NewReader(cr)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read archive: %w", err)
		}
		name := filepath.Clean(hdr.Name)
		if name == "." {
			continue
		}
		mode := fs.FileMode(hdr.Mode).Perm()
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, mode|0o700); err != nil {
				return nil, err
			}
		case tar.TypeReg:
			if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
				return nil, err
			}
			f, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
			if err != nil {
				return nil, err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return nil, err
			}
			if err := f.Sync(); err != nil {
				f.Close()
				return nil, err
			}
			f.Close()
		case tar.TypeSymlink:
			if err := root.Symlink(hdr.Linkname, name); err != nil {
				return nil, err
			}
		default:
			continue // devices, fifos: not expected in volumes
		}
		_ = root.Lchown(name, hdr.Uid, hdr.Gid)
		if hdr.Typeflag != tar.TypeSymlink {
			_ = root.Chmod(name, mode)
			_ = root.Chtimes(name, hdr.ModTime, hdr.ModTime)
		}
	}
	// Drain tar padding so the hash covers the whole stream the sender hashed.
	_, _ = io.Copy(io.Discard, tr)
	sum := hex.EncodeToString(h.Sum(nil))
	n := cr.n
	// Trailer: the sender's checksum of the same bytes.
	trailer, err := br.ReadString('\n')
	for err == nil && strings.TrimSpace(trailer) == "" {
		trailer, err = br.ReadString('\n')
	}
	if err != nil {
		return nil, errors.New("transfer ended without a checksum")
	}
	var want string
	var wantN int64
	if _, err := fmt.Sscanf(strings.TrimSpace(trailer), "SHA256 %s %d", &want, &wantN); err != nil {
		return nil, fmt.Errorf("bad checksum trailer %q", trailer)
	}
	if want != sum || wantN != n {
		return nil, fmt.Errorf("checksum mismatch: sent %s (%d bytes), received %s (%d bytes)", want, wantN, sum, n)
	}
	return &transferResult{Bytes: n, SHA256: sum}, nil
}

func emptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		_ = os.RemoveAll(filepath.Join(dir, e.Name()))
	}
	return nil
}

// VolumeSendMain streams dir as a tar archive to the receiver and waits for its verdict.
func VolumeSendMain(ctx context.Context, to, token, dir string) error {
	var conn net.Conn
	var err error
	for i := 0; i < 60; i++ { // the receiver may still be starting
		conn, err = (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", to)
		if err == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if err != nil {
		return fmt.Errorf("connect to receiver: %w", err)
	}
	defer conn.Close()
	bw := bufio.NewWriterSize(conn, 1<<20)
	fmt.Fprintf(bw, "%s%s\n", transferMagic, token)

	h := sha256.New()
	cw := &countingHashWriter{w: bw, h: h}
	tw := tar.NewWriter(cw)
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if rel == "." {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		link := ""
		if info.Mode()&fs.ModeSymlink != 0 {
			if link, err = os.Readlink(path); err != nil {
				return err
			}
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			_, err = io.Copy(tw, f)
			f.Close()
			return err
		}
		return nil
	})
	if err == nil {
		err = tw.Close()
	}
	if err != nil {
		return fmt.Errorf("archive volume: %w", err)
	}
	sum := hex.EncodeToString(h.Sum(nil))
	fmt.Fprintf(bw, "\nSHA256 %s %d\n", sum, cw.n)
	if err := bw.Flush(); err != nil {
		return err
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.CloseWrite()
	}
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Minute))
	reply, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return fmt.Errorf("receiver did not confirm: %w", err)
	}
	reply = strings.TrimSpace(reply)
	if !strings.HasPrefix(reply, "OK ") {
		return fmt.Errorf("receiver rejected the transfer: %s", strings.TrimPrefix(reply, "ERR "))
	}
	var gotSum string
	var gotN int64
	_, _ = fmt.Sscanf(reply, "OK %s %d", &gotSum, &gotN)
	if gotSum != sum || gotN != cw.n {
		return errors.New("receiver confirmed a different checksum")
	}
	out, _ := json.Marshal(transferResult{Bytes: cw.n, SHA256: sum})
	fmt.Println(string(out))
	return nil
}

type countingHashWriter struct {
	w io.Writer
	h interface {
		io.Writer
		Sum([]byte) []byte
	}
	n int64
}

func (c *countingHashWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	if n > 0 {
		c.h.Write(p[:n])
		c.n += int64(n)
	}
	return n, err
}
