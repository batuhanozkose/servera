package server

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/tayfunerbilen/servera/internal/catalog"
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
	// image is what the service runs now (tag@digest), update a newer image of its tag (ADR 0029).
	image  string
	update *ImageUpdate
	// newerBuild: Servera's PostgreSQL image of this Servera version, when the database runs an
	// older release's build of the same major (ADR 0027); the registry check never sees it, since
	// each release's build has a tag of its own.
	newerBuild string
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
	if in.service.Kind == "database" {
		out = append(out, databaseImageAttention(in)...)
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

// databaseImageAttention lists a newer image of the tag a database runs, and a release whose
// support ends within six months or has ended (ADR 0029).
func databaseImageAttention(in attentionInput) []Attention {
	var out []Attention
	tag, digest := splitImage(in.image)
	if tag == "" {
		return nil
	}
	if in.newerBuild != "" {
		major, _, _ := strings.Cut(imageTag(in.newerBuild), "-")
		out = append(out, Attention{Kind: "database", Title: "A newer build of PostgreSQL " + major + " is available",
			Detail: "This version of Servera brings it: usually security and bug fixes, and newer extensions. Update it from Settings → Database; the database restarts for a few seconds.",
			Tab:    "settings", Section: "database"})
	}
	u := in.update
	if digest == "" && u != nil && u.Image == tag {
		digest = u.CurrentDigest // deployed before digests were recorded: what its node said it runs
	}
	if u != nil && u.Image == tag && digest != "" && u.LatestDigest != digest {
		change := tag
		if u.CurrentVersion != "" && u.LatestVersion != "" && u.CurrentVersion != u.LatestVersion {
			change = fmt.Sprintf("%s (%s → %s)", tag, u.CurrentVersion, u.LatestVersion)
		}
		out = append(out, Attention{Kind: "database", Title: "A newer image is available",
			Detail: fmt.Sprintf("%s: usually security and bug fixes. Update it from Settings → Database, at a moment that suits you.", change),
			Tab:    "settings", Section: "database"})
	}
	engine, version := imageRelease(in.service.Template, tag)
	if u != nil && u.CurrentDigest == digest && u.CurrentVersion != "" {
		version = u.CurrentVersion
	}
	if s, ok := catalog.SupportOf(engine, version, in.now); ok && (s.State == "ending" || s.State == "ended") {
		name := catalog.Get().Engines[engine].Name + " " + s.Cycle
		a := Attention{Kind: "database", Tab: "settings", Section: "database"}
		if s.State == "ended" {
			a.Title = name + " is no longer supported"
			a.Detail = fmt.Sprintf("Its support ended on %s: it gets no more security fixes. Upgrade it in Settings → Version.", s.EOL)
		} else {
			a.Title = name + "'s support ends soon"
			a.Detail = fmt.Sprintf("On %s it stops getting security fixes. Plan the upgrade in Settings → Version.", s.EOL)
		}
		out = append(out, a)
	}
	return out
}

// imageTag is a reference's tag: "18-v0.1.0" for "ghcr.io/o/servera-postgres:18-v0.1.0@sha256:…".
func imageTag(ref string) string {
	name := imageName(ref)
	if r := imageRepo(name); len(r) < len(name) {
		return name[len(r)+1:]
	}
	return ""
}

// newerPostgresBuild is Servera's PostgreSQL image of this release for a database that runs an
// older release's build of the same major, else "".
func (s *Server) newerPostgresBuild(image string) string {
	if image == "" || !serveraPostgres(image) {
		return ""
	}
	major, _, ok := strings.Cut(imageTag(image), "-")
	if !ok || major == "" {
		return ""
	}
	if now := s.postgresImage(major); imageName(now) != imageName(image) {
		return now
	}
	return ""
}

// imageRelease is the catalog engine and release a database image's tag names: postgres:17 and
// Servera's servera-postgres:17-v0.4.0 are PostgreSQL 17, mysql:8.4 MySQL 8.4,
// valkey/valkey-bundle:9-alpine Valkey 9. "" when the tag says none ("latest") or the image is
// another one built on the engine.
func imageRelease(template, tag string) (engine, version string) {
	name, t, _ := strings.Cut(tag[strings.LastIndex(tag, "/")+1:], ":")
	switch {
	case strings.Contains(name, "postgres"):
		engine = "postgres"
	case strings.Contains(name, "mariadb"):
		engine = "mariadb"
	case strings.Contains(name, "mysql"):
		engine = "mysql"
	case strings.Contains(name, "valkey"):
		engine = "valkey"
	case strings.Contains(name, "redis"):
		engine = "redis"
	case strings.Contains(name, "mongo"):
		engine = "mongo"
	default:
		// Another image (Citus, ParadeDB…): its tag is its own release, not the engine's. The
		// version comes from the image itself, when the update check read it.
		return map[string]string{"postgres": "postgres", "mysql": "mysql", "mariadb": "mariadb", "valkey": "valkey", "redis": "redis", "mongo": "mongo"}[template], ""
	}
	if m := releaseTagRe.FindString(t); m != "" {
		version = m
	}
	return engine, version
}

var releaseTagRe = regexp.MustCompile(`^\d+(\.\d+){0,2}`)
