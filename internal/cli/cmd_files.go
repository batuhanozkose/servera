package cli

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/spf13/cobra"
)

// Files inside a running service (`servera service files`) and inside its volumes
// (`servera volume files`). Both run ls/cat/tar in the container through the audited exec
// channel, so nothing is opened on the node and only what the container can read is reachable.

// execStream runs a non-interactive command in the service and copies its stdout to w.
func execStream(ctx context.Context, tg *target, command []string, w io.Writer) (int, string, error) {
	raw, _ := json.Marshal(command)
	params := url.Values{"environment": {tg.env.ID}, "mode": {"cmd"}, "cmd": {string(raw)}, "tty": {"0"}}
	u := strings.Replace(tg.client.URL, "http", "ws", 1) + "/api/v1/services/" + tg.service.Service.ID + "/exec?" + params.Encode()
	ws, resp, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + tg.client.Token}}})
	if err != nil {
		if resp != nil && resp.Body != nil {
			body, _ := io.ReadAll(resp.Body)
			var e struct {
				Error string `json:"error"`
			}
			if json.Unmarshal(body, &e) == nil && e.Error != "" {
				return -1, "", errors.New(e.Error)
			}
		}
		return -1, "", err
	}
	ws.SetReadLimit(16 << 20)
	defer ws.CloseNow()
	_ = wsjson.Write(ctx, ws, execMsg{Type: "eof"})
	var stderr bytes.Buffer
	for {
		var m execMsg
		if err := wsjson.Read(ctx, ws, &m); err != nil {
			return -1, stderr.String(), fmt.Errorf("connection closed: %w", err)
		}
		switch m.Type {
		case "stdout":
			data, _ := base64.StdEncoding.DecodeString(m.Data)
			if _, err := w.Write(data); err != nil {
				return -1, "", err
			}
		case "stderr":
			data, _ := base64.StdEncoding.DecodeString(m.Data)
			if stderr.Len() < 8192 {
				stderr.Write(data)
			}
		case "exit":
			return m.Code, stderr.String(), nil
		case "error":
			return -1, stderr.String(), errors.New(m.Message)
		}
	}
}

func remoteList(ctx context.Context, tg *target, p string) error {
	code, errOut, err := execStream(ctx, tg, []string{"ls", "-la", "--", p}, os.Stdout)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("ls %s: %s", p, strings.TrimSpace(errOut))
	}
	return nil
}

// remoteDownload copies a file or directory from the container to dest on this machine.
func remoteDownload(ctx context.Context, tg *target, src, dest string) error {
	src = path.Clean(src)
	var kind bytes.Buffer
	if _, _, err := execStream(ctx, tg, []string{"sh", "-c", `if [ -d "$1" ]; then echo dir; elif [ -e "$1" ]; then echo file; else echo missing; fi`, "sh", src}, &kind); err != nil {
		return err
	}
	switch strings.TrimSpace(kind.String()) {
	case "missing":
		return fmt.Errorf("%s does not exist in the container", src)
	case "file":
		if dest == "" {
			dest = path.Base(src)
		}
		if st, err := os.Stat(dest); err == nil && st.IsDir() {
			dest = filepath.Join(dest, path.Base(src))
		}
		f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		code, errOut, err := execStream(ctx, tg, []string{"cat", "--", src}, f)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil && code != 0 {
			err = fmt.Errorf("cat %s: %s", src, strings.TrimSpace(errOut))
		}
		if err != nil {
			_ = os.Remove(dest)
			return err
		}
		fmt.Fprintf(os.Stderr, "Downloaded %s → %s\n", src, dest)
		return nil
	case "dir":
		if dest == "" {
			dest = path.Base(src)
			if dest == "/" {
				dest = "root"
			}
		}
		if err := os.MkdirAll(dest, 0o755); err != nil {
			return err
		}
		pr, pw := io.Pipe()
		done := make(chan error, 1)
		var files int
		go func() {
			n, err := extractTar(pr, dest)
			files = n
			_, _ = io.Copy(io.Discard, pr)
			done <- err
		}()
		code, errOut, err := execStream(ctx, tg, []string{"tar", "-C", src, "-cf", "-", "."}, pw)
		_ = pw.Close()
		xerr := <-done
		if err == nil && code != 0 {
			err = fmt.Errorf("tar failed (does the image have tar?): %s", strings.TrimSpace(errOut))
		}
		if err == nil {
			err = xerr
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Downloaded %d files from %s → %s\n", files, src, dest)
		return nil
	}
	return fmt.Errorf("cannot inspect %s: %s", src, kind.String())
}

// extractTar unpacks regular files, directories and symlinks under dest, refusing paths
// that would escape it.
func extractTar(r io.Reader, dest string) (int, error) {
	root, err := os.OpenRoot(dest)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	tr := tar.NewReader(r)
	n := 0
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return n, nil
		}
		if err != nil {
			return n, err
		}
		name := path.Clean(strings.TrimPrefix(h.Name, "./"))
		if name == "." || name == "" {
			continue
		}
		if !filepath.IsLocal(name) {
			return n, fmt.Errorf("refusing unsafe path %q", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o755); err != nil {
				return n, err
			}
		case tar.TypeReg:
			if dir := path.Dir(name); dir != "." {
				if err := root.MkdirAll(dir, 0o755); err != nil {
					return n, err
				}
			}
			f, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(h.Mode&0o777)|0o200)
			if err != nil {
				return n, err
			}
			_, err = io.Copy(f, tr)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return n, err
			}
			n++
		case tar.TypeSymlink:
			_ = root.Symlink(h.Linkname, name)
		}
	}
}

func serviceFilesCmd() *cobra.Command {
	var t targetFlags
	c := &cobra.Command{Use: "files", Short: "List and download files of a running service"}
	ls := &cobra.Command{Use: "browse [PATH]", Aliases: []string{"ls", "list"}, Short: "List a directory in the service's container (default: its working directory)", Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			tg, err := resolve(cmd.Context(), t, true)
			if err != nil {
				return err
			}
			p := "."
			if len(args) == 1 {
				p = args[0]
			}
			return remoteList(cmd.Context(), tg, p)
		}}
	dl := &cobra.Command{Use: "download SRC [DEST]", Short: "Download a file or directory from the service's container", Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			tg, err := resolve(cmd.Context(), t, true)
			if err != nil {
				return err
			}
			dest := ""
			if len(args) == 2 {
				dest = args[1]
			}
			return remoteDownload(cmd.Context(), tg, args[0], dest)
		}}
	for _, sc := range []*cobra.Command{ls, dl} {
		addTargetFlags(sc, &t, true)
	}
	c.AddCommand(ls, dl)
	return c
}

// volumePath maps a path inside a volume to the container path, refusing escapes.
func volumePath(ctx context.Context, tg *target, volume, p string) (string, error) {
	var vs []map[string]any
	if err := tg.client.Do(ctx, http.MethodGet, "/services/"+tg.service.Service.ID+"/volumes"+tg.envQ(), nil, &vs); err != nil {
		return "", err
	}
	if len(vs) == 0 {
		return "", errors.New("the service has no volume")
	}
	var mount string
	for _, v := range vs {
		if volume == "" || v["id"] == volume || v["name"] == volume || v["mountPath"] == volume {
			if mount != "" && volume == "" {
				return "", errors.New("the service has several volumes; pass --volume")
			}
			mount = fmt.Sprint(v["mountPath"])
		}
	}
	if mount == "" {
		return "", fmt.Errorf("volume %q not found", volume)
	}
	rel := path.Clean("/" + strings.TrimPrefix(p, mount))
	return path.Join(mount, rel), nil
}

func volumeFilesCmds(t *targetFlags) []*cobra.Command {
	var volume string
	browse := &cobra.Command{Use: "browse [PATH]", Short: "List files in the service's volume (the service must be running)", Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			tg, err := resolve(cmd.Context(), *t, true)
			if err != nil {
				return err
			}
			p := "/"
			if len(args) == 1 {
				p = args[0]
			}
			full, err := volumePath(cmd.Context(), tg, volume, p)
			if err != nil {
				return err
			}
			return remoteList(cmd.Context(), tg, full)
		}}
	files := &cobra.Command{Use: "files", Short: "Download files from the service's volume"}
	dl := &cobra.Command{Use: "download SRC [DEST]", Short: "Download a file or directory from the volume (SRC is relative to the volume)", Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			tg, err := resolve(cmd.Context(), *t, true)
			if err != nil {
				return err
			}
			full, err := volumePath(cmd.Context(), tg, volume, args[0])
			if err != nil {
				return err
			}
			dest := ""
			if len(args) == 2 {
				dest = args[1]
			}
			return remoteDownload(cmd.Context(), tg, full, dest)
		}}
	ls := &cobra.Command{Use: "ls [PATH]", Short: "List files in the volume", Args: cobra.MaximumNArgs(1), RunE: browse.RunE}
	for _, sc := range []*cobra.Command{browse, dl, ls} {
		addTargetFlags(sc, t, true)
		sc.Flags().StringVarP(&volume, "volume", "v", "", "Volume ID, name or mount path (when the service has several)")
	}
	files.AddCommand(dl, ls)
	return []*cobra.Command{browse, files}
}
