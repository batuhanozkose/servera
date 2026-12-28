package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// DNS through Cloudflare for a custom domain (ADR 0023), from the CLI and MCP: the same plan the
// dashboard's Set Up with Cloudflare shows. A plan that only adds records is applied at once: the
// name points nowhere yet, nothing that works changes. A plan that replaces or removes records moves
// live traffic, so it is only applied when asked for explicitly (replace).

type dnsChange struct {
	Action string `json:"action"`
	Before *struct {
		Type    string `json:"type"`
		Content string `json:"content"`
	} `json:"before,omitempty"`
	After *struct {
		Type    string `json:"type"`
		Content string `json:"content"`
	} `json:"after,omitempty"`
}

type dnsPlan struct {
	Zone    string      `json:"zone"`
	Changes []dnsChange `json:"changes"`
	Hash    string      `json:"hash"`
	Done    bool        `json:"done"`
	// Proxy: Cloudflare's proxy is on now, and Servera turns it back on once the domain is live.
	Proxy bool `json:"proxy"`
}

// DomainDNS is what happened to a custom domain's DNS.
type DomainDNS struct {
	// Status: "set-up" (records created now), "already" (they point here), "needs-confirmation"
	// (existing records would change), or "manual" (Cloudflare cannot do it; Detail says why).
	Status  string      `json:"status"`
	Zone    string      `json:"zone,omitempty"`
	Changes []dnsChange `json:"changes,omitempty"`
	Detail  string      `json:"detail"`
}

func (p dnsPlan) onlyAdds() bool {
	for _, c := range p.Changes {
		if c.Action != "create" && c.Action != "keep" {
			return false
		}
	}
	return true
}

// setUpDomainDNS sets a custom domain's records up through Cloudflare when the installation's token
// can edit its zone. replace allows changing existing records.
func setUpDomainDNS(ctx context.Context, cl *Client, domainID string, replace bool) DomainDNS {
	var p dnsPlan
	if err := cl.Do(ctx, http.MethodGet, "/domains/"+domainID+"/cloudflare", nil, &p); err != nil {
		var ae *APIError
		detail := err.Error()
		if errors.As(err, &ae) {
			detail = ae.Message
			if ae.Status == http.StatusForbidden {
				detail = "only the installation's owner can change DNS through Cloudflare; this token cannot"
			}
		}
		return DomainDNS{Status: "manual", Detail: detail + ". Create the DNS records the domain lists, or set it up in the dashboard."}
	}
	if p.Done {
		return DomainDNS{Status: "already", Zone: p.Zone, Detail: "the records in Cloudflare already point at this service"}
	}
	if !p.onlyAdds() && !replace {
		detail := "this replaces DNS records that exist in Cloudflare now, so traffic that goes elsewhere today would come here. "
		if p.Proxy {
			detail += "Cloudflare's proxy, which is on now, is off until the domain is live and then goes back on by itself; the zone's SSL/TLS mode has to be Full (strict). "
		}
		return DomainDNS{Status: "needs-confirmation", Zone: p.Zone, Changes: p.Changes,
			Detail: detail + "Ask the person, then set it up with replace (MCP: setup-domain-dns; CLI: servera domain dns --replace)"}
	}
	var applied map[string]any
	if err := cl.Do(ctx, http.MethodPost, "/domains/"+domainID+"/cloudflare", map[string]string{"hash": p.Hash}, &applied); err != nil {
		var ae *APIError
		detail := err.Error()
		if errors.As(err, &ae) {
			detail = ae.Message
		}
		return DomainDNS{Status: "manual", Zone: p.Zone, Changes: p.Changes, Detail: "Cloudflare refused: " + detail}
	}
	detail := fmt.Sprintf("records created in Cloudflare (%s); the certificate is issued on the first HTTPS request", p.Zone)
	if p.Proxy {
		detail += ", and Cloudflare's proxy, which was on before, goes back on by itself once the domain is live (the zone's SSL/TLS mode has to be Full (strict))"
	}
	return DomainDNS{Status: "set-up", Zone: p.Zone, Changes: p.Changes, Detail: detail}
}

// findDomainID returns the id of a service's domain by hostname or id.
func findDomainID(ctx context.Context, tg *target, domain string) (string, error) {
	var ds []map[string]any
	if err := tg.client.Do(ctx, http.MethodGet, "/services/"+tg.service.Service.ID+"/domains"+tg.envQ(), nil, &ds); err != nil {
		return "", err
	}
	for _, d := range ds {
		if d["hostname"] == domain || d["id"] == domain {
			return fmt.Sprint(d["id"]), nil
		}
	}
	return "", fmt.Errorf("domain %q not found on this service", domain)
}
