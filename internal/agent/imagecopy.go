package agent

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/moby/moby/client"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// Image copy protocol over a raw TCP connection on the mesh (ADR 0031), framed like a volume
// transfer:
//
//	sender → "SERVERA-IMAGE/1 <token> <estimated bytes>\n" + docker save stream + "\n" + "SHA256 <hex> <bytes>\n"
//	receiver → "OK <hex> <bytes>\n" (or "ERR <message>\n")
//
// The receiver writes the stream to a file, and loads it into Docker only once its SHA-256 and
// length match the sender's: an image that did not arrive whole is never loaded.

const imageCopyMagic = "SERVERA-IMAGE/1 "

// imageCopyDir holds incoming images until they are verified and loaded.
const imageCopyDir = "/var/lib/servera/image-copies"

// ImageReceiveMain accepts exactly one authenticated image stream, verifies it and loads it.
// dir is where the stream is kept while it arrives.
func ImageReceiveMain(ctx context.Context, listen, token, image, dir string) error {
	docker, err := client.New(client.FromEnv)
	if err != nil {
		return err
	}
	defer docker.Close()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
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
		br := bufio.NewReaderSize(conn, 1<<20)
		_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		hello, err := br.ReadString('\n')
		fields := strings.Fields(strings.TrimPrefix(hello, imageCopyMagic))
		if err != nil || !strings.HasPrefix(hello, imageCopyMagic) || len(fields) != 2 ||
			subtle.ConstantTimeCompare([]byte(fields[0]), []byte(token)) != 1 {
			fmt.Fprint(conn, "ERR unauthorized\n")
			conn.Close()
			continue // ignore strangers, keep waiting for the real sender
		}
		_ = conn.SetReadDeadline(time.Time{})
		estimate, _ := strconv.ParseInt(fields[1], 10, 64)
		res, err := receiveImage(ctx, docker, br, dir, image, estimate)
		if err != nil {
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

// receiveImage writes the stream to a file in dir, checks it against the sender's trailer, then
// loads it and checks the image is there under its name.
func receiveImage(ctx context.Context, docker *client.Client, br *bufio.Reader, dir, image string, estimate int64) (*transferResult, error) {
	// The stream and the loaded image each take about its size; keep a margin for the node.
	if free, ok := freeBytes(dir); ok && estimate > 0 && free < 2*estimate+1<<30 {
		return nil, fmt.Errorf("not enough disk: %d MB free, the image needs about %d MB twice over", free>>20, estimate>>20)
	}
	f, err := os.CreateTemp(dir, "image-*.tar")
	if err != nil {
		return nil, err
	}
	defer func() {
		f.Close()
		_ = os.Remove(f.Name())
	}()

	// The sender closes its side after the trailer, so the stream is the whole file: copy it, then
	// take "\nSHA256 <hex> <n>\n" off its end. Everything before that is the archive.
	total, err := io.Copy(f, br)
	if err != nil {
		return nil, fmt.Errorf("read image stream: %w", err)
	}
	trailer, n, err := splitTrailer(f, total)
	if err != nil {
		return nil, err
	}
	if err := f.Truncate(n); err != nil {
		return nil, err
	}
	sum, err := fileSHA256(f.Name())
	if err != nil {
		return nil, err
	}
	var want string
	var wantN int64
	if _, err := fmt.Sscanf(strings.TrimSpace(trailer), "SHA256 %s %d", &want, &wantN); err != nil {
		return nil, fmt.Errorf("bad checksum trailer %q", trailer)
	}
	if want != sum || wantN != n {
		return nil, fmt.Errorf("checksum mismatch: sent %s (%d bytes), received %s (%d bytes)", want, wantN, sum, n)
	}

	// Verified: load it.
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	res, err := docker.ImageLoad(ctx, f, client.ImageLoadWithQuiet(true))
	if err != nil {
		return nil, fmt.Errorf("load image: %w", err)
	}
	defer res.Close()
	if err := loadError(res); err != nil {
		return nil, fmt.Errorf("load image: %w", err)
	}
	if _, err := docker.ImageInspect(ctx, image); err != nil {
		return nil, fmt.Errorf("the loaded archive did not contain %s: %w", image, err)
	}
	return &transferResult{Bytes: n, SHA256: sum}, nil
}

// splitTrailer finds the checksum trailer at the end of a received stream of total bytes. It
// returns the trailer and the archive's length (the stream without the separator and trailer).
func splitTrailer(f *os.File, total int64) (string, int64, error) {
	const tail = 256 // "\nSHA256 " + 64 hex digits + a length fits easily
	start := max(total-tail, 0)
	buf := make([]byte, total-start)
	if _, err := f.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
		return "", 0, err
	}
	i := strings.LastIndex(string(buf), "\nSHA256 ")
	if i < 0 || buf[len(buf)-1] != '\n' {
		return "", 0, errors.New("transfer ended without a checksum")
	}
	return string(buf[i+1:]), start + int64(i), nil
}

// loadError reads Docker's load progress and returns the error it reports, if any.
func loadError(r io.Reader) error {
	dec := json.NewDecoder(r)
	for {
		var msg struct {
			Error       string `json:"error"`
			ErrorDetail struct {
				Message string `json:"message"`
			} `json:"errorDetail"`
		}
		if err := dec.Decode(&msg); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if msg.Error != "" || msg.ErrorDetail.Message != "" {
			return errors.New(firstNonEmpty(msg.ErrorDetail.Message, msg.Error))
		}
	}
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func freeBytes(dir string) (int64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, false
	}
	return int64(st.Bavail) * int64(st.Bsize), true
}

// ImageSendMain streams an image (docker save) to the receiver and waits for its verdict.
func ImageSendMain(ctx context.Context, to, token, image string) error {
	docker, err := client.New(client.FromEnv)
	if err != nil {
		return err
	}
	defer docker.Close()
	insp, err := docker.ImageInspect(ctx, image)
	if err != nil {
		return fmt.Errorf("image %s is not on this node: %w", image, err)
	}
	var conn net.Conn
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
	fmt.Fprintf(bw, "%s%s %d\n", imageCopyMagic, token, insp.Size)

	save, err := docker.ImageSave(ctx, []string{image})
	if err != nil {
		return fmt.Errorf("save image: %w", err)
	}
	h := sha256.New()
	cw := &countingHashWriter{w: bw, h: h}
	_, err = io.Copy(cw, save)
	save.Close()
	if err != nil {
		return fmt.Errorf("save image: %w", err)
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
		return fmt.Errorf("receiver rejected the copy: %s", strings.TrimPrefix(reply, "ERR "))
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

// ImageReceive runs a receiver for one image copy on the host network (the mesh address).
func (r *Runtime) ImageReceive(ctx context.Context, agentImage string, req protocol.ImageReceiveRequest) (*protocol.VolumeTransferResult, error) {
	out, err := r.runImageOneOff(ctx, agentImage, "srv-image-receive-"+shortToken(req.Token),
		[]string{"image-receive", "--listen", req.Listen, "--token", req.Token, "--image", req.Image, "--dir", imageCopyDir})
	if err != nil {
		return nil, err
	}
	return parseTransferResult(out)
}

// ImageSend streams an image of this node to a receiver.
func (r *Runtime) ImageSend(ctx context.Context, agentImage string, req protocol.ImageSendRequest) (*protocol.VolumeTransferResult, error) {
	out, err := r.runImageOneOff(ctx, agentImage, "srv-image-send-"+shortToken(req.Token),
		[]string{"image-send", "--to", req.Target, "--token", req.Token, "--image", req.Image})
	if err != nil {
		return nil, err
	}
	return parseTransferResult(out)
}

// runImageOneOff runs the agent image on the host network with the Docker socket and the directory
// incoming images wait in.
func (r *Runtime) runImageOneOff(ctx context.Context, agentImage, name string, args []string) (string, error) {
	return r.runHostOneOffBinds(ctx, agentImage, name,
		[]string{"/var/run/docker.sock:/var/run/docker.sock", filepath.Dir(imageCopyDir) + ":" + filepath.Dir(imageCopyDir)}, args, 2*time.Hour)
}

func shortToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:6])
}
