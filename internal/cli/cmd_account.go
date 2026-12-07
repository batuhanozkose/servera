package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func loginCmd() *cobra.Command {
	var token, url string
	var browserless bool
	c := &cobra.Command{
		Use:   "login [URL]",
		Short: "Sign in to a Servera installation",
		Long:  "Opens the dashboard to approve this CLI and stores an API token in ~/.config/servera/config.json.\nUse --token for CI (or set SERVERA_URL and SERVERA_TOKEN).",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := LoadConfig()
			if err != nil {
				return err
			}
			if len(args) == 1 {
				url = args[0]
			}
			if url == "" {
				url = cfg.URL
			}
			if url == "" {
				return errors.New("pass the dashboard URL: servera login https://servera.example.com")
			}
			if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
				url = "https://" + url
			}
			cfg.URL = strings.TrimSuffix(url, "/")
			ctx := cmd.Context()
			if token == "" {
				if token, err = deviceLogin(ctx, cfg.URL, browserless); err != nil {
					return err
				}
			}
			cfg.Token = token
			cl, _ := NewClient(cfg)
			me, err := whoami(ctx, cl)
			if err != nil {
				return err
			}
			if err := cfg.Save(); err != nil {
				return err
			}
			fmt.Printf("Logged in as %s on %s\n", bold(me.User.Email), cfg.URL)
			return nil
		},
	}
	c.Flags().StringVar(&token, "token", "", "API token (non-interactive login)")
	c.Flags().BoolVar(&browserless, "browserless", false, "Print the approval URL instead of opening a browser")
	return c
}

// deviceLogin runs the browser approval flow and returns the new API token.
func deviceLogin(ctx context.Context, base string, browserless bool) (string, error) {
	host, _ := os.Hostname()
	anon := &Client{URL: base, HTTP: &http.Client{Timeout: 30 * time.Second}}
	var start struct {
		DeviceCode string `json:"deviceCode"`
		UserCode   string `json:"userCode"`
		VerifyURL  string `json:"verifyUrl"`
		Interval   int    `json:"interval"`
		ExpiresIn  int    `json:"expiresIn"`
	}
	if err := anon.Do(ctx, http.MethodPost, "/cli/login", map[string]string{"client": host}, &start); err != nil {
		return "", fmt.Errorf("cannot reach %s: %w", base, err)
	}
	fmt.Fprintf(os.Stderr, "Your login code: %s\n", bold(start.UserCode))
	if browserless || !isTTY(os.Stdout) {
		fmt.Fprintf(os.Stderr, "Open %s, enter the code and approve the login.\n", start.VerifyURL)
	} else {
		fmt.Fprintf(os.Stderr, "Opening %s: enter the code above and approve the login.\n", start.VerifyURL)
		openBrowser(start.VerifyURL)
	}
	deadline := time.Now().Add(time.Duration(start.ExpiresIn) * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Duration(max(start.Interval, 1)) * time.Second):
		}
		var res struct {
			Token string `json:"token"`
		}
		err := anon.Do(ctx, http.MethodGet, "/cli/login/"+start.DeviceCode, nil, &res)
		var ae *APIError
		switch {
		case err == nil && res.Token != "":
			return res.Token, nil
		case errors.As(err, &ae) && (ae.Status == http.StatusGone || ae.Status == http.StatusForbidden):
			return "", err
		}
	}
	return "", errors.New("login timed out")
}

type meResponse struct {
	User struct {
		ID    string `json:"id"`
		Email string `json:"email"`
		Name  string `json:"name"`
	} `json:"user"`
	Workspaces []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Role string `json:"role"`
	} `json:"workspaces"`
	BaseDomain string `json:"baseDomain"`
}

func whoami(ctx context.Context, cl *Client) (*meResponse, error) {
	var me meResponse
	return &me, cl.Do(ctx, http.MethodGet, "/me", nil, &me)
}

func logoutCmd() *cobra.Command {
	var keep bool
	c := &cobra.Command{Use: "logout", Short: "Revoke and remove the stored API token", RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := LoadConfig()
		if err != nil {
			return err
		}
		revoked := false
		if cl, err := NewClient(cfg); err == nil && !keep {
			var cur struct {
				ID string `json:"id"`
			}
			if cl.Do(cmd.Context(), http.MethodGet, "/tokens/current", nil, &cur) == nil && cur.ID != "" {
				revoked = cl.Do(cmd.Context(), http.MethodDelete, "/tokens/"+cur.ID, nil, nil) == nil
			}
		}
		cfg.Token = ""
		if err := cfg.Save(); err != nil {
			return err
		}
		if revoked {
			fmt.Println("Logged out; the token was revoked.")
		} else {
			fmt.Println("Logged out. The token was not revoked (offline or --keep-token); revoke it in the dashboard if it may have leaked.")
		}
		return nil
	}}
	c.Flags().BoolVar(&keep, "keep-token", false, "Only forget the token locally")
	return c
}

func whoamiCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{Use: "whoami", Short: "Show the signed-in user", RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := LoadConfig()
		if err != nil {
			return err
		}
		cl, err := NewClient(cfg)
		if err != nil {
			return err
		}
		me, err := whoami(cmd.Context(), cl)
		if err != nil {
			return err
		}
		if asJSON {
			return printJSON(me)
		}
		fmt.Printf("%s (%s) on %s\n", bold(me.User.Email), me.User.Name, cfg.URL)
		var cur struct {
			Role     string   `json:"role"`
			Projects []string `json:"projects"`
		}
		if cl.Do(cmd.Context(), http.MethodGet, "/tokens/current", nil, &cur) == nil && (cur.Role != "" || cur.Projects != nil) {
			scope := "all projects"
			if cur.Projects != nil {
				scope = fmt.Sprintf("%d project(s)", len(cur.Projects))
			}
			fmt.Printf("Token scope: %s, role ceiling %s\n", scope, firstNonEmpty(cur.Role, "none"))
		}
		return nil
	}}
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

func saveLink(cfg *Config, l Link) error {
	wd, _ := os.Getwd()
	cfg.Links[wd] = l
	return cfg.Save()
}

func initCmd() *cobra.Command {
	var name string
	var asJSON bool
	c := &cobra.Command{Use: "init", Aliases: []string{"new"}, Short: "Create a new project and link this directory to it", RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := LoadConfig()
		if err != nil {
			return err
		}
		cl, err := NewClient(cfg)
		if err != nil {
			return err
		}
		if name == "" {
			wd, _ := os.Getwd()
			name = baseName(wd)
		}
		var res struct {
			Project     Project     `json:"project"`
			Environment Environment `json:"environment"`
		}
		if err := cl.Do(cmd.Context(), http.MethodPost, "/projects", map[string]string{"name": name}, &res); err != nil {
			return err
		}
		if err := saveLink(cfg, Link{ProjectID: res.Project.ID, ProjectName: res.Project.Name, EnvironmentID: res.Environment.ID, EnvironmentName: res.Environment.Name}); err != nil {
			return err
		}
		if asJSON {
			return printJSON(res)
		}
		fmt.Printf("Created project %s and linked it to this directory (%s)\n", bold(res.Project.Name), res.Environment.Name)
		return nil
	}}
	c.Flags().StringVarP(&name, "name", "n", "", "Project name (defaults to the directory name)")
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

func baseName(p string) string {
	parts := strings.Split(strings.TrimRight(p, "/"), "/")
	return parts[len(parts)-1]
}

func listProjects(cmd *cobra.Command, asJSON bool) error {
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	cl, err := NewClient(cfg)
	if err != nil {
		return err
	}
	ps, err := cl.Projects(cmd.Context())
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(ps)
	}
	rows := [][]string{{dim("NAME"), dim("SERVICES"), dim("ID")}}
	for _, p := range ps {
		rows = append(rows, []string{p.Name, fmt.Sprint(p.Services), dim(p.ID)})
	}
	table(rows)
	return nil
}

func listCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List all projects", RunE: func(cmd *cobra.Command, _ []string) error {
		return listProjects(cmd, asJSON)
	}}
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

func projectCmd() *cobra.Command {
	c := &cobra.Command{Use: "project", Aliases: []string{"projects"}, Short: "Manage projects"}
	var asJSON, yes bool
	list := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List all projects", RunE: func(cmd *cobra.Command, _ []string) error {
		return listProjects(cmd, asJSON)
	}}
	list.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	var t targetFlags
	del := &cobra.Command{Use: "delete", Aliases: []string{"rm", "remove"}, Short: "Delete a project (databases get a final backup first)", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, false)
		if err != nil {
			return err
		}
		if err := confirm(fmt.Sprintf("Delete project %s and stop all its services?", tg.project.Name), yes); err != nil {
			return err
		}
		if err := tg.client.Do(cmd.Context(), http.MethodDelete, "/projects/"+tg.project.ID, map[string]string{"confirmName": tg.project.Name}, nil); err != nil {
			return err
		}
		fmt.Println("Deleted", tg.project.Name)
		return nil
	}}
	addTargetFlags(del, &t, false)
	del.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation")
	c.AddCommand(list, linkCmd(), del)
	return c
}

func linkCmd() *cobra.Command {
	var t targetFlags
	var asJSON bool
	c := &cobra.Command{Use: "link", Short: "Link this directory to a project, environment and service", RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		cfg, err := LoadConfig()
		if err != nil {
			return err
		}
		cl, err := NewClient(cfg)
		if err != nil {
			return err
		}
		var p Project
		if t.project != "" {
			if p, err = cl.ResolveProject(ctx, t.project); err != nil {
				return err
			}
		} else {
			ps, err := cl.Projects(ctx)
			if err != nil {
				return err
			}
			names := make([]string, len(ps))
			for i, x := range ps {
				names[i] = x.Name
			}
			i, err := choose("Select a project", names)
			if err != nil {
				return err
			}
			p = ps[i]
		}
		var env Environment
		if t.environment != "" {
			if env, err = cl.ResolveEnvironment(ctx, p.ID, t.environment); err != nil {
				return err
			}
		} else {
			envs, err := cl.Environments(ctx, p.ID)
			if err != nil {
				return err
			}
			names := make([]string, len(envs))
			for i, x := range envs {
				names[i] = x.Name
			}
			i, err := choose("Select an environment", names)
			if err != nil {
				return err
			}
			env = envs[i]
		}
		l := Link{ProjectID: p.ID, ProjectName: p.Name, EnvironmentID: env.ID, EnvironmentName: env.Name}
		if t.service != "" {
			s, err := cl.ResolveService(ctx, p.ID, env.ID, t.service)
			if err != nil {
				return err
			}
			l.ServiceID, l.ServiceName = s.Service.ID, s.Service.Name
		}
		if err := saveLink(cfg, l); err != nil {
			return err
		}
		if asJSON {
			return printJSON(l)
		}
		msg := fmt.Sprintf("Linked to %s (%s)", bold(p.Name), env.Name)
		if l.ServiceName != "" {
			msg += " service " + bold(l.ServiceName)
		}
		fmt.Println(msg)
		return nil
	}}
	addTargetFlags(c, &t, true)
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

func unlinkCmd() *cobra.Command {
	return &cobra.Command{Use: "unlink", Short: "Remove this directory's link", RunE: func(*cobra.Command, []string) error {
		cfg, err := LoadConfig()
		if err != nil {
			return err
		}
		wd, _ := os.Getwd()
		_, dir, ok := cfg.LinkFor(wd)
		if !ok {
			return errors.New("this directory is not linked")
		}
		delete(cfg.Links, dir)
		if err := cfg.Save(); err != nil {
			return err
		}
		fmt.Println("Unlinked", dir)
		return nil
	}}
}

func statusCmd() *cobra.Command {
	var t targetFlags
	var asJSON bool
	c := &cobra.Command{Use: "status", Short: "Show the linked project's services and their state", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, false)
		if err != nil {
			return err
		}
		svcs, err := tg.client.Canvas(cmd.Context(), tg.project.ID, tg.env.ID)
		if err != nil {
			return err
		}
		if asJSON {
			return printJSON(map[string]any{"project": tg.project, "environment": tg.env, "services": svcs})
		}
		fmt.Printf("Project: %s\nEnvironment: %s\n\n", bold(tg.project.Name), tg.env.Name)
		rows := [][]string{{dim("SERVICE"), dim("STATUS"), dim("DOMAIN"), dim("CPU"), dim("MEMORY")}}
		for _, s := range svcs {
			st := "not deployed"
			if s.Deployment != nil {
				st = s.Deployment.Status
			}
			dom := ""
			if len(s.Domains) > 0 {
				dom = s.Domains[0].Hostname
			}
			rows = append(rows, []string{s.Service.Name, statusColor(st), dom, fmt.Sprintf("%.1f%%", s.CPU), fmt.Sprintf("%.0f MB", s.MemoryMB)})
		}
		table(rows)
		return nil
	}}
	addTargetFlags(c, &t, false)
	c.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	return c
}

func openCmd() *cobra.Command {
	var t targetFlags
	var printOnly bool
	c := &cobra.Command{Use: "open", Short: "Open the project in the dashboard", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, false)
		if err != nil {
			return err
		}
		u := tg.cfg.URL + "/projects/" + tg.project.ID
		if printOnly || !isTTY(os.Stdout) {
			fmt.Println(u)
			return nil
		}
		openBrowser(u)
		return nil
	}}
	addTargetFlags(c, &t, false)
	c.Flags().BoolVar(&printOnly, "print", false, "Print the URL instead of opening it")
	return c
}

func docsCmd() *cobra.Command {
	return &cobra.Command{Use: "docs", Short: "Open the Servera documentation", Run: func(*cobra.Command, []string) {
		u := "https://github.com/tayfunerbilen/servera/tree/main/docs"
		if isTTY(os.Stdout) {
			openBrowser(u)
		}
		fmt.Println(u)
	}}
}
