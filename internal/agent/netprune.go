package agent

import (
	"context"
	"strings"
	"time"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/stringid"
)

// DefaultNetworkGrace keeps a network the desired state does not list for a while: a one-off
// (a pre-deploy command, a cron run) creates its environment's network before the desired
// state lists it.
const DefaultNetworkGrace = 10 * time.Minute

// prunePerPass caps the networks removed in one pass: after an upgrade a node can have hundreds
// of networks of long-deleted environments, and the edge leaves each one; they go a few at a time.
const prunePerPass = 10

// prunableNetwork says whether an environment network can go: no desired state lists it,
// it is older than grace, and nothing but system containers is attached to it.
func prunableNetwork(n network.Inspect, want map[string]bool, system []string, now time.Time, grace time.Duration) bool {
	if !strings.HasPrefix(n.Name, "servera-env-") || want[n.Name] {
		return false
	}
	if n.Created.IsZero() || now.Sub(n.Created) < grace {
		return false
	}
	for _, ep := range n.Containers {
		if !isSystem(ep.Name, system) {
			return false
		}
	}
	return true
}

func isSystem(name string, system []string) bool {
	for _, s := range system {
		if s == name {
			return true
		}
	}
	return false
}

// pruneNetworks removes the networks of environments that are gone from this node. Each
// holds one of the node's 256 subnets, which the control plane hands out again once the
// environment has been deleted for a while.
func (r *Runtime) pruneNetworks(ctx context.Context, desired []string) error {
	want := map[string]bool{}
	for _, n := range desired {
		want[n] = true
	}
	res, err := r.docker.NetworkList(ctx, client.NetworkListOptions{
		Filters: client.Filters{}.Add("label", LabelManaged+"=true"),
	})
	if err != nil {
		return err
	}
	now := time.Now()
	removed := 0
	var have []string // what the node has once this pass is done
	defer func() {
		r.mu.Lock()
		r.envNets = append([]string{}, have...)
		r.mu.Unlock()
	}()
	for _, s := range res.Items {
		if !strings.HasPrefix(s.Name, "servera-env-") {
			continue
		}
		if want[s.Name] {
			have = append(have, s.Name)
			continue
		}
		have = append(have, s.Name) // until it is gone
		if removed >= prunePerPass {
			continue // the next pass
		}
		insp, err := r.docker.NetworkInspect(ctx, s.ID, client.NetworkInspectOptions{})
		if err != nil {
			continue
		}
		grace := r.networkGrace
		if grace <= 0 {
			grace = DefaultNetworkGrace
		}
		if !prunableNetwork(insp.Network, want, r.systemContainers, now, grace) {
			continue
		}
		for id := range insp.Network.Containers {
			_, _ = r.docker.NetworkDisconnect(ctx, s.ID, client.NetworkDisconnectOptions{Container: id, Force: true})
		}
		if _, err := r.docker.NetworkRemove(ctx, s.ID, client.NetworkRemoveOptions{}); err != nil {
			// Not an error of the desired state: the network stays reported, so its subnet is
			// not handed out again. Docker can keep an endpoint of a removed container until it
			// restarts.
			r.mu.Lock()
			first := !r.stuckNets[s.Name]
			if r.stuckNets == nil {
				r.stuckNets = map[string]bool{}
			}
			r.stuckNets[s.Name] = true
			r.mu.Unlock()
			if first {
				r.log.Warn("cannot remove the network of a gone environment; its subnet stays taken", "network", s.Name, "err", err)
			}
			continue
		}
		have = have[:len(have)-1]
		removed++
		r.log.Info("removed network of a gone environment", "network", s.Name, "id", stringid.TruncateID(s.ID))
	}
	return nil
}

// EnvNetworks returns the environment networks the node had at the last cleanup, nil before
// the first one.
func (r *Runtime) EnvNetworks() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.envNets == nil {
		return nil
	}
	return append([]string{}, r.envNets...)
}
