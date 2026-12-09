package server

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/tayfunerbilen/servera/internal/model"
)

// Attention is something about a service that works but needs a person: a domain that does not
// point here yet, a variable that does not resolve, an app with nothing to deploy. Broken things
// are failures (red) and edits waiting for a deploy are changes (blue); these are amber
// (experience.md, "Attention"). Each says where it is fixed, so the dashboard can take you there.
type Attention struct {
	Kind   string `json:"kind"` // domain | variables | source | database
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	// Tab is the inspector tab where it is fixed, Section the part of Settings (networking,
	// source), Target the item there (a hostname).
	Tab     string `json:"tab"`
	Section string `json:"section,omitempty"`
	Target  string `json:"target,omitempty"`
}

// attentionInput is what the rules look at for one service in one environment.
type attentionInput struct {
	service  Service
	config   model.ServiceConfig
	domains  []Domain
	warnings []string          // from resolving its variables
	resolved map[string]string // its resolved environment
	// cloudflareConnected: a Cloudflare token is configured, so a domain in one of its zones can
	// be set up from the dashboard.
	cloudflareConnected bool
	// rebuild: the database's rebuild that is switched and not finished, if any; now: when the
	// rules look.
	rebuild *Rebuild
	now     time.Time
}

// rebuildWait is how long a switched rebuild may keep the previous data before it is listed: the
// person checks the rebuilt database first, but the previous data doubles what the volume holds.
const rebuildWait = 7 * 24 * time.Hour

// serviceAttention lists what needs a person, most pressing first. Only what someone can act on:
// a domain still waiting for its first check, or one whose certificate is being issued, is not
// listed.
func serviceAttention(in attentionInput) []Attention {
	var out []Attention
	if in.service.Kind == "app" && in.config.Source.Type == "" {
		out = append(out, Attention{Kind: "source", Title: "No source connected",
			Detail: "Connect a repository or an image so it can be deployed.", Tab: "settings", Section: "source"})
	}
	for _, d := range in.domains {
		if d.Kind != "custom" {
			continue
		}
		var title string
		switch d.DNS.State {
		case DNSMissing:
			title = d.Hostname + " has no DNS record"
		case DNSElsewhere:
			title = d.Hostname + " does not point here"
			if d.DNS.Provider != "" {
				title = d.Hostname + " still points at " + d.DNS.Provider
			}
		case DNSProxied:
			title = d.Hostname + " is behind Cloudflare's proxy"
		default:
			continue
		}
		out = append(out, Attention{Kind: "domain", Title: title, Detail: domainNextStep(d, in.cloudflareConnected),
			Tab: "settings", Section: "networking", Target: d.Hostname})
	}
	seen := map[string]bool{}
	for _, w := range in.warnings {
		if seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, Attention{Kind: "variables", Title: "A variable does not resolve", Detail: upperFirst(w) + ".", Tab: "variables"})
	}
	if rb := in.rebuild; rb != nil && rb.Status == "switched" && rb.Step == "" && rb.SwitchedAt != nil && in.now.Sub(*rb.SwitchedAt) > rebuildWait {
		out = append(out, Attention{Kind: "database", Title: "A rebuild waits to be finished",
			Detail: fmt.Sprintf("The data from before the rebuild (%s) still takes space on the volume. Finish the rebuild, or Roll Back.", humanBytes(rb.Doc.SizeBytes)),
			Tab:    "settings", Section: "database"})
	}
	var railway []string
	for k, v := range in.resolved {
		if strings.Contains(v, ".up.railway.app") {
			railway = append(railway, k)
		}
	}
	if len(railway) > 0 {
		sort.Strings(railway)
		title, verb := "Variables still point at Railway", "name"
		if len(railway) == 1 {
			title, verb = "A variable still points at Railway", "names"
		}
		out = append(out, Attention{Kind: "variables", Title: title,
			Detail: fmt.Sprintf("%s %s a Railway address, which stops working when the Railway project is removed.", strings.Join(railway, ", "), verb),
			Tab:    "variables"})
	}
	return out
}

// domainNextStep says what to do about a custom domain that is not served here yet.
func domainNextStep(d Domain, cloudflareConnected bool) string {
	switch {
	case d.CloudflareZone != "":
		return "Set it up with Cloudflare from its domain settings: Servera shows the change before making it."
	case d.DNS.DNSHost == "Cloudflare" && !cloudflareConnected:
		return "Its DNS is on Cloudflare: connect Cloudflare in Settings and Servera sets the record up for you, or create it yourself."
	case d.DNS.State == DNSProxied:
		return "Where it leads cannot be seen from outside. If it still goes to the old host, point the record here and turn the proxy off until the certificate is issued."
	default:
		return "Create the DNS record shown in its domain settings."
	}
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
