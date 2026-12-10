package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"
)

// The voter's door on the mesh (ADR 0033). The agent runs on the system bridge, and a reply
// from it to another server must take the path the request came by (a server with strict
// reverse-path filtering drops anything else); so, like volume and image transfers, the voter is
// reached on the server's own mesh address, by a small container on the host's network that
// passes each connection to the agent's voter over a unix socket on the agent's data volume. It
// takes connections only from other servers' mesh addresses: never from a container of an
// environment, on this server or another.

const (
	voterRelayName  = "servera-voter"
	voterSocketName = "voter.sock"
	relayMaxConns   = 64
	relayIdle       = 30 * time.Second
)

// RunVoterRelay accepts TCP on listen from addresses in allow only, and joins each connection to
// the unix socket.
func RunVoterRelay(ctx context.Context, listen, socket string, allow netip.Prefix, log *slog.Logger) error {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", listen)
	if err != nil {
		return err
	}
	return serveVoterRelay(ctx, ln, socket, allow, log)
}

func serveVoterRelay(ctx context.Context, ln net.Listener, socket string, allow netip.Prefix, log *slog.Logger) error {
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	slots := make(chan struct{}, relayMaxConns)
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return err
		}
		ap, err := netip.ParseAddrPort(c.RemoteAddr().String())
		if err != nil || !allow.Contains(ap.Addr().Unmap()) {
			c.Close()
			continue
		}
		select {
		case slots <- struct{}{}:
		default:
			c.Close() // too many at once: the caller retries
			continue
		}
		go func() {
			defer func() { <-slots }()
			relayConn(c, socket, log)
		}()
	}
}

// deadlineConn ends a connection idle for relayIdle.
type deadlineConn struct{ net.Conn }

func (d deadlineConn) Read(p []byte) (int, error) {
	_ = d.Conn.SetReadDeadline(time.Now().Add(relayIdle))
	return d.Conn.Read(p)
}

func relayConn(c net.Conn, socket string, log *slog.Logger) {
	defer c.Close()
	u, err := net.DialTimeout("unix", socket, 5*time.Second)
	if err != nil {
		log.Warn("voter relay: the agent's voter is not there", "err", err)
		return
	}
	defer u.Close()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(u, deadlineConn{c})
		if uc, ok := u.(*net.UnixConn); ok {
			_ = uc.CloseWrite()
		}
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(c, deadlineConn{u})
		if tc, ok := c.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	wg.Wait()
}

// dataMount is how the agent's own data directory is mounted: the relay mounts the same to reach
// the socket.
func (r *Runtime) dataMount(ctx context.Context, dataDir string) (mount.Mount, error) {
	insp, err := r.docker.ContainerInspect(ctx, r.agentContainer(), client.ContainerInspectOptions{})
	if err != nil {
		return mount.Mount{}, err
	}
	for _, m := range insp.Container.Mounts {
		if m.Destination != dataDir {
			continue
		}
		if m.Type == mount.TypeVolume {
			return mount.Mount{Type: mount.TypeVolume, Source: m.Name, Target: dataDir}, nil
		}
		return mount.Mount{Type: mount.TypeBind, Source: m.Source, Target: dataDir}, nil
	}
	return mount.Mount{}, fmt.Errorf("the agent's data directory %s is not a mount", dataDir)
}

// ensureVoterRelay runs the relay for listen, replacing one with other settings or another image.
func (r *Runtime) ensureVoterRelay(ctx context.Context, image, listen, dataDir string) error {
	dm, err := r.dataMount(ctx, dataDir)
	if err != nil {
		return err
	}
	if err := r.ensureImage(ctx, image); err != nil {
		return err
	}
	img, err := r.docker.ImageInspect(ctx, image)
	if err != nil {
		return err
	}
	socket := strings.TrimSuffix(dataDir, "/") + "/takeover/" + voterSocketName
	args := []string{"voter-relay", "--listen", listen, "--socket", socket}
	sum := sha256.Sum256([]byte(img.ID + "\x00" + strings.Join(args, "\x00") + "\x00" + dm.Source))
	hash := hex.EncodeToString(sum[:8])
	insp, err := r.docker.ContainerInspect(ctx, voterRelayName, client.ContainerInspectOptions{})
	if err == nil && insp.Container.State != nil && insp.Container.State.Running && insp.Container.Config.Labels[LabelConfigHash] == hash {
		return nil
	}
	if err == nil {
		_, _ = r.docker.ContainerRemove(ctx, voterRelayName, client.ContainerRemoveOptions{Force: true})
	}
	created, err := r.docker.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:  voterRelayName,
		Image: image,
		Config: &container.Config{
			Cmd:    args,
			Labels: map[string]string{LabelManaged: "true", LabelKind: "system", LabelConfigHash: hash},
		},
		HostConfig: &container.HostConfig{
			NetworkMode:    "host",
			RestartPolicy:  container.RestartPolicy{Name: container.RestartPolicyAlways},
			Mounts:         []mount.Mount{dm},
			ReadonlyRootfs: true,
			CapDrop:        []string{"ALL"},
			SecurityOpt:    []string{"no-new-privileges"},
		},
	})
	if err != nil {
		return err
	}
	_, err = r.docker.ContainerStart(ctx, created.ID, client.ContainerStartOptions{})
	return err
}

// removeVoterRelay removes the relay (no register on this node any more).
func (r *Runtime) removeVoterRelay(ctx context.Context) {
	_, _ = r.docker.ContainerRemove(ctx, voterRelayName, client.ContainerRemoveOptions{Force: true})
}
