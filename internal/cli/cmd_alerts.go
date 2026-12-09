package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

// Webhooks (per project) and monitors (per service): CLI commands and MCP tools.

type webhookInfo struct {
	ID             string   `json:"id"`
	URL            string   `json:"url"`
	Format         string   `json:"format"`
	Events         []string `json:"events"`
	Enabled        bool     `json:"enabled"`
	LastStatus     string   `json:"lastStatus"`
	LastError      string   `json:"lastError"`
	LastDeliveryAt string   `json:"lastDeliveryAt"`
}

func listWebhooks(ctx context.Context, tg *target) ([]webhookInfo, []string, error) {
	var res struct {
		Webhooks []webhookInfo `json:"webhooks"`
		Events   []string      `json:"events"`
	}
	err := tg.client.Do(ctx, http.MethodGet, "/projects/"+tg.project.ID+"/webhooks", nil, &res)
	return res.Webhooks, res.Events, err
}

func findWebhook(ctx context.Context, tg *target, ref string) (webhookInfo, error) {
	hs, _, err := listWebhooks(ctx, tg)
	if err != nil {
		return webhookInfo{}, err
	}
	for _, h := range hs {
		if h.ID == ref || strings.HasPrefix(h.ID, ref) && len(ref) >= 8 {
			return h, nil
		}
	}
	if ref == "" && len(hs) == 1 {
		return hs[0], nil
	}
	return webhookInfo{}, fmt.Errorf("webhook %q not found", ref)
}

type monitorInfo struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Metric          string   `json:"metric"`
	Comparison      string   `json:"comparison"`
	Threshold       float64  `json:"threshold"`
	DurationMinutes int      `json:"durationMinutes"`
	Enabled         bool     `json:"enabled"`
	State           string   `json:"state"`
	LastValue       *float64 `json:"lastValue"`
}

func webhookCmd() *cobra.Command {
	var t targetFlags
	var asJSON, yes bool
	var events []string
	c := &cobra.Command{Use: "webhook", Aliases: []string{"webhooks"}, Short: "Send deployment, backup and monitor events to a URL (Slack and Discord supported)"}
	list := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List the project's webhooks", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, false)
		if err != nil {
			return err
		}
		hs, all, err := listWebhooks(cmd.Context(), tg)
		if err != nil {
			return err
		}
		if asJSON {
			return printJSON(hs)
		}
		rows := [][]string{{dim("ID"), dim("URL"), dim("FORMAT"), dim("EVENTS"), dim("LAST")}}
		for _, h := range hs {
			ev := strings.Join(h.Events, ",")
			if len(h.Events) == len(all) {
				ev = "all"
			}
			last := h.LastStatus
			if h.LastError != "" {
				last = red(truncate(h.LastError, 40))
			}
			if !h.Enabled {
				last = dim("disabled")
			}
			rows = append(rows, []string{h.ID[:8], h.URL, h.Format, ev, last})
		}
		table(rows)
		return nil
	}}
	add := &cobra.Command{Use: "add URL", Short: "Add a webhook (all events unless --event is given)", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		tg, err := resolve(cmd.Context(), t, false)
		if err != nil {
			return err
		}
		var res struct {
			Webhook webhookInfo `json:"webhook"`
			Secret  string      `json:"secret"`
		}
		if err := tg.client.Do(cmd.Context(), http.MethodPost, "/projects/"+tg.project.ID+"/webhooks", map[string]any{"url": args[0], "events": events}, &res); err != nil {
			return err
		}
		if asJSON {
			return printJSON(res)
		}
		fmt.Printf("Added webhook %s (%s)\n", res.Webhook.ID[:8], res.Webhook.Format)
		fmt.Printf("Signing secret (shown once): %s\n", bold(res.Secret))
		fmt.Println(dim("Verify X-Servera-Signature = sha256=HMAC_SHA256(secret, X-Servera-Timestamp + \".\" + body)."))
		return nil
	}}
	add.Flags().StringArrayVar(&events, "event", nil, "Event to send (repeatable): deployment.succeeded, deployment.failed, deployment.crashed, deployment.recovered, deployment.restored, backup.failed, monitor.triggered, monitor.resolved")
	test := &cobra.Command{Use: "test [ID]", Short: "Send a test event", Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		tg, err := resolve(cmd.Context(), t, false)
		if err != nil {
			return err
		}
		h, err := findWebhook(cmd.Context(), tg, strings.Join(args, ""))
		if err != nil {
			return err
		}
		var d struct {
			StatusCode int    `json:"statusCode"`
			Error      string `json:"error"`
			DurationMS int    `json:"durationMs"`
		}
		if err := tg.client.Do(cmd.Context(), http.MethodPost, "/webhooks/"+h.ID+"/test", nil, &d); err != nil {
			return err
		}
		if asJSON {
			return printJSON(d)
		}
		if d.Error != "" {
			return errors.New("delivery failed: " + d.Error)
		}
		fmt.Printf("Delivered (HTTP %d, %d ms)\n", d.StatusCode, d.DurationMS)
		return nil
	}}
	del := &cobra.Command{Use: "delete ID", Aliases: []string{"rm", "remove"}, Short: "Delete a webhook", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		tg, err := resolve(cmd.Context(), t, false)
		if err != nil {
			return err
		}
		h, err := findWebhook(cmd.Context(), tg, args[0])
		if err != nil {
			return err
		}
		if err := confirm("Delete webhook to "+h.URL+"?", yes); err != nil {
			return err
		}
		return tg.client.Do(cmd.Context(), http.MethodDelete, "/webhooks/"+h.ID, nil, nil)
	}}
	del.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation")
	for _, sc := range []*cobra.Command{list, add, test, del} {
		addTargetFlags(sc, &t, false)
		sc.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	}
	c.AddCommand(list, add, test, del)
	return c
}

func monitorCmd() *cobra.Command {
	var t targetFlags
	var asJSON, yes, below bool
	var name string
	var threshold float64
	var duration int
	c := &cobra.Command{Use: "monitor", Aliases: []string{"monitors"}, Short: "Alert (through webhooks) when a service metric crosses a threshold"}
	list := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List the service's monitors", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, true)
		if err != nil {
			return err
		}
		var res struct {
			Monitors []monitorInfo     `json:"monitors"`
			Metrics  map[string]string `json:"metrics"`
		}
		if err := tg.client.Do(cmd.Context(), http.MethodGet, "/services/"+tg.service.Service.ID+"/monitors"+tg.envQ(), nil, &res); err != nil {
			return err
		}
		if asJSON {
			return printJSON(res.Monitors)
		}
		rows := [][]string{{dim("ID"), dim("NAME"), dim("CONDITION"), dim("STATE"), dim("LAST VALUE")}}
		for _, m := range res.Monitors {
			v := "–"
			if m.LastValue != nil {
				v = fmt.Sprintf("%.4g", *m.LastValue)
			}
			st := m.State
			if st == "alerting" {
				st = red(st)
			} else {
				st = green(st)
			}
			if !m.Enabled {
				st = dim("disabled")
			}
			rows = append(rows, []string{m.ID[:8], m.Name, fmt.Sprintf("%s %s %g for %dm", m.Metric, m.Comparison, m.Threshold, m.DurationMinutes), st, v})
		}
		table(rows)
		return nil
	}}
	add := &cobra.Command{Use: "add METRIC", Short: "Add a monitor: cpu_percent, memory_mb, memory_percent, restarts, http_error_rate, http_p95_ms, http_requests",
		Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
			tg, err := resolve(cmd.Context(), t, true)
			if err != nil {
				return err
			}
			cmp := "above"
			if below {
				cmp = "below"
			}
			var m monitorInfo
			if err := tg.client.Do(cmd.Context(), http.MethodPost, "/services/"+tg.service.Service.ID+"/monitors"+tg.envQ(),
				map[string]any{"name": name, "metric": args[0], "comparison": cmp, "threshold": threshold, "durationMinutes": duration}, &m); err != nil {
				return err
			}
			if asJSON {
				return printJSON(m)
			}
			fmt.Printf("Added monitor %s: %s %s %g for %d minute(s)\n", m.ID[:8], m.Metric, m.Comparison, m.Threshold, m.DurationMinutes)
			fmt.Println(dim("Alerts are sent to the project's webhooks (servera webhook add URL)."))
			return nil
		}}
	add.Flags().Float64Var(&threshold, "threshold", 0, "Threshold value")
	add.Flags().IntVar(&duration, "for", 5, "Minutes the condition must hold (or the window for http_* and restarts)")
	add.Flags().BoolVar(&below, "below", false, "Alert when the value is below the threshold (default: above)")
	add.Flags().StringVar(&name, "name", "", "Name shown in alerts")
	_ = add.MarkFlagRequired("threshold")
	del := &cobra.Command{Use: "delete ID", Aliases: []string{"rm", "remove"}, Short: "Delete a monitor", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		tg, err := resolve(cmd.Context(), t, true)
		if err != nil {
			return err
		}
		var res struct {
			Monitors []monitorInfo `json:"monitors"`
		}
		if err := tg.client.Do(cmd.Context(), http.MethodGet, "/services/"+tg.service.Service.ID+"/monitors"+tg.envQ(), nil, &res); err != nil {
			return err
		}
		for _, m := range res.Monitors {
			if m.ID == args[0] || len(args[0]) >= 8 && strings.HasPrefix(m.ID, args[0]) {
				if err := confirm("Delete monitor "+m.Name+"?", yes); err != nil {
					return err
				}
				return tg.client.Do(cmd.Context(), http.MethodDelete, "/monitors/"+m.ID, nil, nil)
			}
		}
		return errors.New("monitor not found")
	}}
	del.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation")
	for _, sc := range []*cobra.Command{list, add, del} {
		addTargetFlags(sc, &t, true)
		sc.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	}
	c.AddCommand(list, add, del)
	return c
}

func registerAlertTools(s *mcp.Server) {
	tool(s, "list-webhooks", "Webhooks of a project, with the events they receive and their last delivery result.", func(ctx context.Context, in projectIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), false)
		if err != nil {
			return nil, err
		}
		hs, events, err := listWebhooks(ctx, tg)
		return map[string]any{"webhooks": hs, "availableEvents": events}, err
	}, readOnly)

	type createHookIn struct {
		projectIn
		URL    string   `json:"url" jsonschema:"Receiver URL; Slack and Discord webhook URLs get their own message format"`
		Events []string `json:"events,omitempty" jsonschema:"Events to send (default: all): deployment.succeeded, deployment.failed, deployment.crashed, deployment.recovered, deployment.restored, backup.failed, monitor.triggered, monitor.resolved"`
	}
	tool(s, "create-webhook", "Add a webhook to a project. Returns the signing secret once.", func(ctx context.Context, in createHookIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), false)
		if err != nil {
			return nil, err
		}
		var res map[string]any
		return res, tg.client.Do(ctx, http.MethodPost, "/projects/"+tg.project.ID+"/webhooks", map[string]any{"url": in.URL, "events": in.Events}, &res)
	})

	type updateHookIn struct {
		projectIn
		Webhook string   `json:"webhook" jsonschema:"Webhook ID"`
		URL     string   `json:"url,omitempty"`
		Events  []string `json:"events,omitempty"`
		Enabled *bool    `json:"enabled,omitempty"`
	}
	tool(s, "update-webhook", "Change a webhook's URL, events or enabled state.", func(ctx context.Context, in updateHookIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), false)
		if err != nil {
			return nil, err
		}
		h, err := findWebhook(ctx, tg, in.Webhook)
		if err != nil {
			return nil, err
		}
		body := map[string]any{"url": in.URL, "enabled": in.Enabled}
		if in.Events != nil {
			body["events"] = in.Events
		}
		var out map[string]any
		return out, tg.client.Do(ctx, http.MethodPatch, "/webhooks/"+h.ID, body, &out)
	})

	type hookRefIn struct {
		projectIn
		Webhook string `json:"webhook" jsonschema:"Webhook ID"`
	}
	tool(s, "delete-webhook", "Delete a webhook.", func(ctx context.Context, in hookRefIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), false)
		if err != nil {
			return nil, err
		}
		h, err := findWebhook(ctx, tg, in.Webhook)
		if err != nil {
			return nil, err
		}
		return "deleted", tg.client.Do(ctx, http.MethodDelete, "/webhooks/"+h.ID, nil, nil)
	}, destructive)

	tool(s, "test-webhook", "Send a test event to a webhook and report the receiver's response.", func(ctx context.Context, in hookRefIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), false)
		if err != nil {
			return nil, err
		}
		h, err := findWebhook(ctx, tg, in.Webhook)
		if err != nil {
			return nil, err
		}
		var out map[string]any
		return out, tg.client.Do(ctx, http.MethodPost, "/webhooks/"+h.ID+"/test", nil, &out)
	})

	tool(s, "list-monitors", "Monitors of a service with their state and last measured value, plus the available metrics.", func(ctx context.Context, in serviceIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), true)
		if err != nil {
			return nil, err
		}
		var out map[string]any
		return out, tg.client.Do(ctx, http.MethodGet, "/services/"+tg.service.Service.ID+"/monitors"+tg.envQ(), nil, &out)
	}, readOnly)

	tool(s, "create-monitor", "Alert through the project's webhooks when a service metric crosses a threshold.", func(ctx context.Context, in mcpMonitorIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), true)
		if err != nil {
			return nil, err
		}
		var out map[string]any
		return out, tg.client.Do(ctx, http.MethodPost, "/services/"+tg.service.Service.ID+"/monitors"+tg.envQ(), in.body(), &out)
	})

	type updateMonitorIn struct {
		mcpMonitorIn
		Monitor string `json:"monitor" jsonschema:"Monitor ID"`
	}
	tool(s, "update-monitor", "Change a monitor's threshold, window, metric, name or enabled state.", func(ctx context.Context, in updateMonitorIn) (any, error) {
		cl, err := apiClient()
		if err != nil {
			return nil, err
		}
		var out map[string]any
		return out, cl.Do(ctx, http.MethodPatch, "/monitors/"+in.Monitor, in.body(), &out)
	})

	type monitorRefIn struct {
		Monitor string `json:"monitor" jsonschema:"Monitor ID"`
	}
	tool(s, "delete-monitor", "Delete a monitor.", func(ctx context.Context, in monitorRefIn) (any, error) {
		cl, err := apiClient()
		if err != nil {
			return nil, err
		}
		return "deleted", cl.Do(ctx, http.MethodDelete, "/monitors/"+in.Monitor, nil, nil)
	}, destructive)
}

type mcpMonitorIn struct {
	serviceIn
	Name            string   `json:"name,omitempty"`
	Metric          string   `json:"metric,omitempty" jsonschema:"cpu_percent, memory_mb, memory_percent, restarts, http_error_rate (%), http_p95_ms, http_requests (per minute)"`
	Comparison      string   `json:"comparison,omitempty" jsonschema:"above (default) or below"`
	Threshold       *float64 `json:"threshold,omitempty"`
	DurationMinutes int      `json:"durationMinutes,omitempty" jsonschema:"Minutes the condition must hold; the window for http_* and restarts (default 5)"`
	Enabled         *bool    `json:"enabled,omitempty"`
}

func (in mcpMonitorIn) body() map[string]any {
	b := map[string]any{"name": in.Name, "metric": in.Metric, "comparison": in.Comparison, "durationMinutes": in.DurationMinutes}
	if in.Threshold != nil {
		b["threshold"] = *in.Threshold
	}
	if in.Enabled != nil {
		b["enabled"] = *in.Enabled
	}
	return b
}
