package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// A service's stable private address (ADR 0028). A small container on the environment network
// owns the service's names and an address pinned for its life, and forwards in the kernel, inside
// its own network namespace, to whatever runs the service now: every TCP and UDP port, DNAT to the
// targets and MASQUERADE so the replies come back through it. Deploys, restarts, rebuilds and moves
// to another node change the targets with an atomic rule swap; the name never stops resolving and
// the address never changes, so no client, whatever it caches, is left behind. With no target (the
// moment between an old container stopping and the next starting) a connection is refused at once
// by the holder's own kernel, and the client's retry reaches the same address.

// LabelKind value of address holders.
const kindAddress = "address"

// addressScript runs in the holder: it creates Servera's chains once (they are lost when the
// holder restarts with a new network namespace) and swaps their rules from stdin atomically.
// Then it forgets the connections to targets that are gone, so the next packet of such a
// connection is sent to a target that is there, which resets it at once: a client is not left
// talking to a server that is no more. A connection is found by where its replies come from: it
// was sent to the holder's address, rewritten to the target's.
const addressScript = `set -e
iptables -w -t nat -N SERVERA-ADDR 2>/dev/null || true
iptables -w -t nat -N SERVERA-ADDR-POST 2>/dev/null || true
iptables -w -t nat -C PREROUTING -j SERVERA-ADDR 2>/dev/null || iptables -w -t nat -A PREROUTING -j SERVERA-ADDR
iptables -w -t nat -C POSTROUTING -j SERVERA-ADDR-POST 2>/dev/null || iptables -w -t nat -A POSTROUTING -j SERVERA-ADDR-POST
iptables-restore -w --noflush
for ip in $GONE; do conntrack -D --reply-src "$ip" >/dev/null 2>&1 || true; done`

// addressRules are the holder's NAT rules for its targets, spread evenly (each rule takes its
// share of what the rules before it left).
func addressRules(targets []string) string {
	var b strings.Builder
	b.WriteString("*nat\n:SERVERA-ADDR - [0:0]\n:SERVERA-ADDR-POST - [0:0]\n")
	for _, proto := range []string{"tcp", "udp"} {
		for i, t := range targets {
			b.WriteString("-A SERVERA-ADDR -i eth0 -p " + proto)
			if left := len(targets) - i; left > 1 {
				fmt.Fprintf(&b, " -m statistic --mode random --probability %.6f", 1/float64(left))
			}
			b.WriteString(" -j DNAT --to-destination " + t + "\n")
		}
	}
	b.WriteString("-A SERVERA-ADDR-POST -m conntrack --ctstate DNAT -j MASQUERADE\nCOMMIT\n")
	return b.String()
}

// addressHash covers what requires a new holder: its network and names. Targets change in place.
func addressHash(a protocol.Address) string {
	raw, _ := json.Marshal([]any{a.Network, a.Aliases})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:12])
}

// applied is what a holder's rules were last set to, keyed by the holder's container and start.
type appliedRules struct {
	key     string
	targets []string
}

// applyAddresses converges the address holders and their targets. keep are the workload
// containers that may serve (desired and not about to be removed); only running ones count.
func (r *Runtime) applyAddresses(ctx context.Context, addrs []protocol.Address, keep map[string]bool) error {
	if addrs == nil {
		return nil // a control plane that does not manage addresses: leave the holders alone
	}
	res, err := r.docker.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: client.Filters{}.Add("label", LabelManaged+"=true").Add("label", LabelKind+"="+kindAddress),
	})
	if err != nil {
		return err
	}
	existing := map[string]container.Summary{}
	for _, c := range res.Items {
		existing[strings.TrimPrefix(c.Names[0], "/")] = c
	}
	var errs []error
	want := map[string]bool{}
	for _, a := range addrs {
		want[a.Name] = true
		if err := r.applyAddress(ctx, a, existing, keep); err != nil {
			errs = append(errs, fmt.Errorf("address %s: %w", a.Name, err))
		}
	}
	for name, c := range existing {
		if !want[name] {
			r.log.Info("removing address", "name", name)
			_ = r.removeContainer(ctx, c.ID, 1)
			r.mu.Lock()
			delete(r.rules, name)
			r.mu.Unlock()
		}
	}
	return errors.Join(errs...)
}

func (r *Runtime) applyAddress(ctx context.Context, a protocol.Address, existing map[string]container.Summary, keep map[string]bool) error {
	hash := addressHash(a)
	cur, ok := existing[a.Name]
	if ok && cur.Labels[LabelConfigHash] != hash {
		// New names or another network: the holder is replaced. Rare (a service's names are
		// its slug), and the next one keeps the address when it can.
		_ = r.removeContainer(ctx, cur.ID, 1)
		ok = false
	}
	if !ok {
		if err := r.createAddress(ctx, a, hash); err != nil {
			return err
		}
	} else if cur.State != container.StateRunning {
		if _, err := r.docker.ContainerStart(ctx, cur.ID, client.ContainerStartOptions{}); err != nil {
			return err
		}
	}
	insp, err := r.docker.ContainerInspect(ctx, a.Name, client.ContainerInspectOptions{})
	if err != nil {
		return err
	}
	if insp.Container.State == nil || !insp.Container.State.Running {
		return errors.New("the holder is not running")
	}
	var targets []string
	for _, name := range a.Local {
		if !keep[name] {
			continue
		}
		if ip := r.runningIP(ctx, name, a.Network); ip != "" {
			targets = append(targets, ip)
		}
	}
	targets = append(targets, a.Remote...)
	slices.Sort(targets)
	targets = slices.Compact(targets)

	key := insp.Container.ID + "@" + insp.Container.State.StartedAt
	r.mu.Lock()
	prev, seen := r.rules[a.Name]
	r.mu.Unlock()
	if seen && prev.key == key && slices.Equal(prev.targets, targets) {
		return nil
	}
	var gone []string
	for _, t := range prev.targets {
		if !slices.Contains(targets, t) {
			gone = append(gone, t)
		}
	}
	res, err := r.ExecCapture(ctx, protocol.ExecCaptureRequest{
		Container: insp.Container.ID, Cmd: []string{"sh", "-c", addressScript},
		Env: map[string]string{"GONE": strings.Join(gone, " ")}, Stdin: addressRules(targets),
	})
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("set its rules: %s", strings.TrimSpace(res.Stderr))
	}
	r.mu.Lock()
	r.rules[a.Name] = appliedRules{key: key, targets: targets}
	r.mu.Unlock()
	if !slices.Equal(prev.targets, targets) {
		r.log.Info("address targets", "name", a.Name, "targets", strings.Join(targets, ","))
	}
	return nil
}

// runningIP is a running container's address on a network, else "".
func (r *Runtime) runningIP(ctx context.Context, name, netName string) string {
	insp, err := r.docker.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	if err != nil || insp.Container.State == nil || !insp.Container.State.Running || insp.Container.NetworkSettings == nil {
		return ""
	}
	if ep, ok := insp.Container.NetworkSettings.Networks[netName]; ok && ep != nil && ep.IPAddress.IsValid() {
		return ep.IPAddress.String()
	}
	return ""
}

func (r *Runtime) createAddress(ctx context.Context, a protocol.Address, hash string) error {
	if err := r.ensureImage(ctx, r.agentImage); err != nil {
		return err
	}
	cfg := &container.Config{
		Image: r.agentImage,
		// Nothing runs but a sleep: the holder is its network namespace.
		Entrypoint: []string{"/bin/sh", "-c", "trap 'exit 0' TERM INT; while :; do sleep 86400 & wait $!; done"},
		// Not LabelService: what finds a service's containers by it (logs, tests) must not find this.
		Labels: map[string]string{LabelManaged: "true", LabelKind: kindAddress, "dev.servera.address-of": a.ServiceID,
			LabelConfigHash: hash},
	}
	host := &container.HostConfig{
		RestartPolicy:  container.RestartPolicy{Name: container.RestartPolicyAlways},
		CapDrop:        []string{"ALL"},
		CapAdd:         []string{"NET_ADMIN"},
		SecurityOpt:    []string{"no-new-privileges:true"},
		ReadonlyRootfs: true,
		Tmpfs:          map[string]string{"/run": "size=1m"}, // iptables' lock
		Sysctls: map[string]string{
			"net.ipv4.ip_forward":                  "1",
			"net.ipv4.conf.all.send_redirects":     "0",
			"net.ipv4.conf.default.send_redirects": "0",
		},
	}
	create := func(ip netip.Addr) error {
		ep := &network.EndpointSettings{Aliases: a.Aliases}
		if ip.IsValid() {
			ep.IPAMConfig = &network.EndpointIPAMConfig{IPv4Address: ip}
		}
		created, err := r.docker.ContainerCreate(ctx, client.ContainerCreateOptions{
			Name: a.Name, Config: cfg, HostConfig: host,
			NetworkingConfig: &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{a.Network: ep}},
		})
		if err != nil {
			return err
		}
		if _, err := r.docker.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
			_, _ = r.docker.ContainerRemove(context.WithoutCancel(ctx), created.ID, client.ContainerRemoveOptions{Force: true})
			return err
		}
		return nil
	}
	// The address is pinned, so the holder keeps it when Docker or the node restarts. It is taken
	// from the top of the subnet: Docker hands out addresses from the bottom.
	if ip := r.freeTopAddress(ctx, a.Network); ip.IsValid() {
		if err := create(ip); err == nil {
			r.log.Info("address created", "name", a.Name, "ip", ip)
			return nil
		} else {
			r.log.Warn("could not pin the address; letting Docker choose", "name", a.Name, "err", err)
		}
	}
	return create(netip.Addr{})
}

// freeTopAddress is the highest unused address of a network with a configured subnet, else none
// (a network whose subnet Docker chose cannot have addresses pinned in it).
func (r *Runtime) freeTopAddress(ctx context.Context, netName string) netip.Addr {
	insp, err := r.docker.NetworkInspect(ctx, netName, client.NetworkInspectOptions{})
	if err != nil || len(insp.Network.IPAM.Config) == 0 {
		return netip.Addr{}
	}
	cfg := insp.Network.IPAM.Config[0]
	prefix := cfg.Subnet.Masked()
	if !prefix.IsValid() || !prefix.Addr().Is4() || prefix.Bits() > 29 {
		return netip.Addr{}
	}
	used := map[netip.Addr]bool{cfg.Gateway: true}
	for _, ep := range insp.Network.Containers {
		used[ep.IPv4Address.Addr()] = true
	}
	// The broadcast address, then down.
	last := prefix.Addr().As4()
	host := uint32(1)<<(32-prefix.Bits()) - 1
	v := uint32(last[0])<<24 | uint32(last[1])<<16 | uint32(last[2])<<8 | uint32(last[3])
	for i := uint32(1); i < host && i < 64; i++ {
		n := v + host - i
		ip := netip.AddrFrom4([4]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)})
		if !used[ip] {
			return ip
		}
	}
	return netip.Addr{}
}
