package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

// Commands that complete the Railway CLI surface: delete, cron list, templates search,
// domain status, postgres pitr status, api and mcp install.

func deleteCmd() *cobra.Command {
	c := projectCmd()
	for _, sc := range c.Commands() {
		if sc.Name() == "delete" {
			c.RemoveCommand(sc)
			sc.Use, sc.Short = "delete", "Delete the linked (or given) project; databases get a final backup first"
			sc.Aliases = nil
			return sc
		}
	}
	panic("project delete command missing")
}

func cronListCmd() *cobra.Command {
	var t targetFlags
	var asJSON bool
	c := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List cron services and their schedules", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, false)
		if err != nil {
			return err
		}
		var canvas struct {
			Services []struct {
				Service    Service     `json:"service"`
				Deployment *Deployment `json:"deployment"`
				Config     struct {
					Deploy struct {
						CronSchedule string `json:"cronSchedule"`
						StartCommand string `json:"startCommand"`
					} `json:"deploy"`
				} `json:"config"`
			} `json:"services"`
		}
		if err := tg.client.Do(cmd.Context(), http.MethodGet, "/projects/"+tg.project.ID+"/canvas"+tg.envQ(), nil, &canvas); err != nil {
			return err
		}
		type row struct {
			Service  string `json:"service"`
			Schedule string `json:"schedule"`
			Command  string `json:"command"`
			Status   string `json:"status"`
		}
		out := []row{}
		for _, s := range canvas.Services {
			if s.Config.Deploy.CronSchedule == "" {
				continue
			}
			st := "not deployed"
			if s.Deployment != nil {
				st = s.Deployment.Status
			}
			out = append(out, row{s.Service.Name, s.Config.Deploy.CronSchedule, s.Config.Deploy.StartCommand, st})
		}
		if asJSON {
			return printJSON(out)
		}
		if len(out) == 0 {
			fmt.Println("No cron services in", tg.env.Name)
			return nil
		}
		rows := [][]string{{dim("SERVICE"), dim("SCHEDULE (UTC)"), dim("COMMAND"), dim("STATUS")}}
		for _, r := range out {
			rows = append(rows, []string{r.Service, r.Schedule, truncate(r.Command, 50), statusColor(r.Status)})
		}
		table(rows)
		return nil
	}}
	addTargetFlags(c, &t, false)
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

func templatesSearchCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{Use: "search [QUERY]", Short: "Search templates", Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		cl, err := apiClient()
		if err != nil {
			return err
		}
		var ts []map[string]any
		if err := cl.Do(cmd.Context(), http.MethodGet, "/templates", nil, &ts); err != nil {
			return err
		}
		query := ""
		if len(args) == 1 {
			query = strings.ToLower(args[0])
		}
		out := []map[string]any{}
		for _, t := range ts {
			raw, _ := json.Marshal(t)
			if query == "" || strings.Contains(strings.ToLower(string(raw)), query) {
				out = append(out, t)
			}
		}
		if asJSON {
			return printJSON(out)
		}
		rows := [][]string{{dim("TEMPLATE"), dim("NAME"), dim("DESCRIPTION")}}
		for _, t := range out {
			rows = append(rows, []string{fmt.Sprint(t["key"]), fmt.Sprint(t["name"]), truncate(fmt.Sprint(t["description"]), 60)})
		}
		table(rows)
		fmt.Println(dim("Deploy one with: servera deploy -t <template>"))
		return nil
	}}
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

func domainStatusCmd() *cobra.Command {
	var t targetFlags
	var asJSON bool
	c := &cobra.Command{Use: "status DOMAIN", Short: "Check DNS and certificate status of a domain", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		res, err := domainStatusCheck(cmd.Context(), t, args[0])
		if err != nil {
			return err
		}
		if asJSON {
			return printJSON(res)
		}
		keys := make([]string, 0, len(res))
		for k := range res {
			if k != "config" {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Printf("%-9s %v\n", k+":", res[k])
		}
		return nil
	}}
	c.Flags().StringVar(&t.project, "project", "", "Project ID or name (defaults to linked project)")
	c.Flags().StringVarP(&t.environment, "environment", "e", "", "Environment ID or name")
	c.Flags().StringVarP(&t.service, "service", "s", "", "Service ID or name")
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

func pitrStatusCmd() *cobra.Command {
	var t targetFlags
	var asJSON bool
	c := &cobra.Command{Use: "status", Short: "Show whether point-in-time recovery is on and how far back it reaches", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, true)
		if err != nil {
			return err
		}
		var out map[string]any
		if err := tg.client.Do(cmd.Context(), http.MethodGet, "/services/"+tg.service.Service.ID+"/recovery"+tg.envQ(), nil, &out); err != nil {
			return err
		}
		if asJSON {
			return printJSON(out)
		}
		fmt.Printf("Service:        %s\n", tg.service.Service.Name)
		fmt.Printf("PITR enabled:   %v\n", out["pitr"])
		if e, ok := out["earliest"]; ok && e != nil {
			fmt.Printf("Earliest point: %v\n", e)
		}
		if w, ok := out["walShipping"]; ok && w != nil {
			raw, _ := json.Marshal(w)
			fmt.Printf("WAL shipping:   %s\n", raw)
		}
		fmt.Printf("Off-site:       %v\n", out["offsite"])
		return nil
	}}
	addTargetFlags(c, &t, true)
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

// apiCmd calls the Servera REST API directly (the counterpart of `railway api`).
func apiCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "api METHOD PATH [JSON_BODY]",
		Short: "Call the Servera API with your token, e.g. `servera api GET /projects`",
		Long:  "PATH is relative to /api/v1. Use - as JSON_BODY to read the body from stdin. The response is printed as returned.",
		Args:  cobra.RangeArgs(2, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := apiClient()
			if err != nil {
				return err
			}
			method := strings.ToUpper(args[0])
			path := "/" + strings.TrimPrefix(strings.TrimPrefix(args[1], "/api/v1"), "/")
			var body io.Reader
			if len(args) == 3 {
				raw := []byte(args[2])
				if args[2] == "-" {
					if raw, err = io.ReadAll(os.Stdin); err != nil {
						return err
					}
				}
				if !json.Valid(raw) {
					return errors.New("JSON_BODY is not valid JSON")
				}
				body = bytes.NewReader(raw)
			}
			ct := ""
			if body != nil {
				ct = "application/json"
			}
			resp, err := cl.req(cmd.Context(), method, path, body, ct)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			raw, _ := io.ReadAll(resp.Body)
			var pretty bytes.Buffer
			if json.Indent(&pretty, raw, "", "  ") == nil {
				raw = pretty.Bytes()
			}
			if len(raw) > 0 {
				fmt.Println(string(raw))
			}
			if resp.StatusCode >= 300 {
				return &exitError{code: 1}
			}
			return nil
		},
	}
	return c
}

// mcpInstallCmd registers `servera mcp` with AI coding agents.
func mcpInstallCmd() *cobra.Command {
	var agent string
	var project bool
	c := &cobra.Command{Use: "install", Short: "Add the Servera MCP server to Claude Code, Cursor or VS Code", RunE: func(cmd *cobra.Command, _ []string) error {
		self, err := os.Executable()
		if err != nil {
			self = "servera"
		}
		switch agent {
		case "claude", "claude-code":
			if _, err := exec.LookPath("claude"); err != nil {
				fmt.Printf("Claude Code is not on PATH. Run this once it is installed:\n\n  claude mcp add servera -- %s mcp\n", self)
				return nil
			}
			scope := "user"
			if project {
				scope = "project"
			}
			p := exec.CommandContext(cmd.Context(), "claude", "mcp", "add", "--scope", scope, "servera", "--", self, "mcp")
			p.Stdout, p.Stderr = os.Stdout, os.Stderr
			return p.Run()
		case "cursor", "vscode":
			file := filepath.Join(".cursor", "mcp.json")
			key := "mcpServers"
			if agent == "vscode" {
				file, key = filepath.Join(".vscode", "mcp.json"), "servers"
			}
			if !project {
				home, _ := os.UserHomeDir()
				if agent == "vscode" {
					fmt.Printf("For VS Code add this to .vscode/mcp.json (run with --project to write it here):\n\n")
					raw, _ := json.MarshalIndent(map[string]any{key: map[string]any{"servera": map[string]any{"command": self, "args": []string{"mcp"}}}}, "", "  ")
					fmt.Println(string(raw))
					return nil
				}
				file = filepath.Join(home, file)
			}
			return mergeMCPConfig(file, key, self)
		}
		return fmt.Errorf("unknown agent %q (claude, cursor, vscode)", agent)
	}}
	c.Flags().StringVar(&agent, "agent", "claude", "claude, cursor or vscode")
	c.Flags().BoolVar(&project, "project", false, "Install for this project only instead of for your user")
	return c
}

func mergeMCPConfig(file, key, self string) error {
	doc := map[string]any{}
	if raw, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("%s is not valid JSON; add the server by hand", file)
		}
	}
	servers, _ := doc[key].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	servers["servera"] = map[string]any{"command": self, "args": []string{"mcp"}}
	doc[key] = servers
	raw, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(file, append(raw, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Println("Added the servera MCP server to", file)
	return nil
}
