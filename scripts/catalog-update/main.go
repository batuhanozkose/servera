// Command catalog-update refreshes the version catalog (ADR 0029) from endoflife.date: each
// engine's release cycles, their end of support and latest patch release. It never changes which
// series Servera offers; it lists new ones for a person to consider.
//
//	go run ./scripts/catalog-update [-file internal/catalog/catalog.json] [-report report.md]
//
// The file is rewritten only when a cycle changed; the report (Markdown, for the pull request the
// weekly workflow opens) says what changed.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/tayfunerbilen/servera/internal/catalog"
)

// oldest is the end of support before which a cycle is left out: older series are of no use.
const oldest = "2020-01-01"

func main() {
	file := flag.String("file", "internal/catalog/catalog.json", "the catalog to refresh")
	report := flag.String("report", "", "write a Markdown summary of the changes here")
	flag.Parse()

	b, err := os.ReadFile(*file)
	if err != nil {
		log.Fatal(err)
	}
	var c catalog.Catalog
	if err := json.Unmarshal(b, &c); err != nil {
		log.Fatal(err)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	var changes, fresh []string
	keys := make([]string, 0, len(c.Engines))
	for k := range c.Engines {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		e := c.Engines[k]
		cycles, err := fetch(client, e.Product)
		if err != nil {
			log.Fatalf("%s: %v", e.Product, err)
		}
		changes = append(changes, diff(e.Name, e.Cycles, cycles)...)
		fresh = append(fresh, newSeries(k, e, cycles)...)
		e.Cycles = cycles
		c.Engines[k] = e
	}
	if len(changes) > 0 {
		c.Checked = time.Now().UTC().Format("2006-01-02")
		out, err := json.MarshalIndent(c, "", "  ")
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(*file, append(out, '\n'), 0o644); err != nil {
			log.Fatal(err)
		}
	}
	var md strings.Builder
	md.WriteString("The weekly check of [endoflife.date](https://endoflife.date) found changes to the version catalog ([ADR 0029](docs/adr/0029-pinned-images-and-version-catalog.md)).\n\n")
	if len(changes) > 0 {
		md.WriteString("### Changed\n\n")
		for _, l := range changes {
			md.WriteString("- " + l + "\n")
		}
	}
	if len(fresh) > 0 {
		md.WriteString("\n### New series not offered yet\n\nOffering one is a change of its own: its image, its upgrade path and its tests.\n\n")
		for _, l := range fresh {
			md.WriteString("- " + l + "\n")
		}
	}
	fmt.Print(md.String())
	if *report != "" {
		if err := os.WriteFile(*report, []byte(md.String()), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

func fetch(client *http.Client, product string) ([]catalog.Cycle, error) {
	resp, err := client.Get("https://endoflife.date/api/" + product + ".json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("endoflife.date answered %s", resp.Status)
	}
	var rows []struct {
		Cycle  any `json:"cycle"`
		EOL    any `json:"eol"`
		Latest any `json:"latest"`
		LTS    any `json:"lts"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&rows); err != nil {
		return nil, err
	}
	out := []catalog.Cycle{}
	for _, r := range rows {
		c := catalog.Cycle{Cycle: str(r.Cycle), Latest: str(r.Latest)}
		if s, ok := r.EOL.(string); ok {
			c.EOL = s // a date; false means none announced, true means ended without a date
		}
		if r.EOL == true {
			continue
		}
		c.LTS = r.LTS == true || str(r.LTS) != ""
		if c.Cycle == "" || (c.EOL != "" && c.EOL < oldest) {
			continue
		}
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, b catalog.Cycle) int {
		switch {
		case catalog.Newer(a.Cycle, b.Cycle):
			return -1
		case catalog.Newer(b.Cycle, a.Cycle):
			return 1
		}
		return 0
	})
	return out, nil
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strings.TrimSuffix(fmt.Sprintf("%g", x), ".0")
	}
	return ""
}

func diff(name string, before, after []catalog.Cycle) []string {
	old := map[string]catalog.Cycle{}
	for _, c := range before {
		old[c.Cycle] = c
	}
	var out []string
	for _, c := range after {
		o, ok := old[c.Cycle]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("%s %s added (support until %s)", name, c.Cycle, orNone(c.EOL)))
		case o.EOL != c.EOL:
			out = append(out, fmt.Sprintf("%s %s: support until %s (was %s)", name, c.Cycle, orNone(c.EOL), orNone(o.EOL)))
		case o.Latest != c.Latest:
			out = append(out, fmt.Sprintf("%s %s: latest release %s (was %s)", name, c.Cycle, c.Latest, orNone(o.Latest)))
		case o.LTS != c.LTS:
			out = append(out, fmt.Sprintf("%s %s: LTS %v", name, c.Cycle, c.LTS))
		}
		delete(old, c.Cycle)
	}
	for _, c := range before {
		if _, gone := old[c.Cycle]; gone {
			out = append(out, fmt.Sprintf("%s %s left out (support ended before %s)", name, c.Cycle, oldest))
		}
	}
	return out
}

// newSeries lists the series newer than the newest offered one. MySQL and MariaDB are offered as
// LTS releases only, Valkey and MongoDB by major.
func newSeries(key string, e catalog.Engine, cycles []catalog.Cycle) []string {
	if len(e.Offered) == 0 {
		return nil
	}
	newest := e.Offered[0]
	seen := map[string]bool{}
	var out []string
	for _, c := range cycles {
		v := c.Cycle
		switch key {
		case "mysql", "mariadb":
			if !c.LTS {
				continue
			}
		case "valkey", "mongo":
			v = strings.Split(v, ".")[0]
		}
		if catalog.Newer(v, newest) && !seen[v] {
			seen[v] = true
			out = append(out, fmt.Sprintf("%s %s (support until %s; Servera offers %s)", e.Name, v, orNone(c.EOL), strings.Join(e.Offered, ", ")))
		}
	}
	return out
}

func orNone(s string) string {
	if s == "" {
		return "not announced"
	}
	return s
}
