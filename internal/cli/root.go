package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// Version is set by the build.
var Version = "dev"

// Execute runs the CLI.
func Execute() int {
	root := NewRoot()
	if err := root.Execute(); err != nil {
		var ee *exitError
		if errors.As(err, &ee) {
			return ee.code
		}
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	return 0
}

type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

func NewRoot() *cobra.Command {
	root := &cobra.Command{
		Use:           "servera",
		Short:         "Deploy and operate apps and databases on your Servera installation",
		Long:          "servera is the command-line interface for Servera. Command names and flags follow the Railway CLI, so existing habits and scripts carry over.",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       Version,
	}
	root.AddCommand(
		loginCmd(), logoutCmd(), whoamiCmd(),
		initCmd(), listCmd(), projectCmd(), linkCmd(), unlinkCmd(), statusCmd(), openCmd(), docsCmd(),
		environmentCmd(), serviceCmd(), addCmd(),
		upCmd(), deploymentCmd(), redeployCmd(), restartCmd(), downCmd(), scaleCmd(),
		logsCmd(), variableCmd(), domainCmd(), volumeCmd(),
		runCmd(), shellCmd(), connectCmd(), sshCmd(),
		cronCmd(), metricsCmd(), templatesCmd(), deployTemplateCmd(),
		backupCmd(), postgresCmd(), nodeCmd(),
		configCmd(), tokenCmd(), tcpProxyCmd(), composeCmd(), bucketCmd(), webhookCmd(), monitorCmd(), deleteCmd(), apiCmd(), mcpCmd(), versionCmd(),
	)
	return root
}

// ---- target resolution ---------------------------------------------------------------------------

type targetFlags struct {
	project, environment, service string
}

func addTargetFlags(c *cobra.Command, t *targetFlags, withService bool) {
	c.Flags().StringVarP(&t.project, "project", "p", "", "Project ID or name (defaults to linked project)")
	c.Flags().StringVarP(&t.environment, "environment", "e", "", "Environment ID or name (defaults to linked environment)")
	if withService {
		c.Flags().StringVarP(&t.service, "service", "s", "", "Service ID or name (defaults to linked service)")
	}
}

type target struct {
	cfg     *Config
	client  *Client
	project Project
	env     Environment
	service *CanvasService
}

// resolve finds the project, environment and (if needService) service from flags or the
// directory's link. A single non-database service is chosen automatically.
func resolve(ctx context.Context, t targetFlags, needService bool) (*target, error) {
	cfg, err := LoadConfig()
	if err != nil {
		return nil, err
	}
	cl, err := NewClient(cfg)
	if err != nil {
		return nil, err
	}
	wd, _ := os.Getwd()
	link, _, linked := cfg.LinkFor(wd)
	out := &target{cfg: cfg, client: cl}
	switch {
	case t.project != "":
		if out.project, err = cl.ResolveProject(ctx, t.project); err != nil {
			return nil, err
		}
	case linked:
		out.project = Project{ID: link.ProjectID, Name: link.ProjectName}
	default:
		return nil, errors.New("no linked project: run `servera link` or pass --project")
	}
	envRef := t.environment
	if envRef == "" && linked && link.ProjectID == out.project.ID {
		envRef = link.EnvironmentID
	}
	if out.env, err = cl.ResolveEnvironment(ctx, out.project.ID, envRef); err != nil {
		return nil, err
	}
	if !needService {
		return out, nil
	}
	svcRef := t.service
	if svcRef == "" && linked && link.ProjectID == out.project.ID {
		svcRef = link.ServiceID
	}
	if svcRef != "" {
		s, err := cl.ResolveService(ctx, out.project.ID, out.env.ID, svcRef)
		if err != nil {
			return nil, err
		}
		out.service = &s
		return out, nil
	}
	svcs, err := cl.Canvas(ctx, out.project.ID, out.env.ID)
	if err != nil {
		return nil, err
	}
	var apps []CanvasService
	for _, s := range svcs {
		if s.Service.Kind == "app" {
			apps = append(apps, s)
		}
	}
	if len(apps) == 1 {
		out.service = &apps[0]
		return out, nil
	}
	if len(svcs) == 0 {
		return nil, errors.New("the project has no services: create one with `servera add` or `servera up`")
	}
	names := []string{}
	for _, s := range svcs {
		names = append(names, s.Service.Name)
	}
	return nil, fmt.Errorf("several services in %s/%s; pass --service (%s) or run `servera service link`", out.project.Name, out.env.Name, strings.Join(names, ", "))
}

func (t *target) envQ() string { return q("environment", t.env.ID) }

// ---- output helpers --------------------------------------------------------------------------------

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func table(rows [][]string) {
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	for _, r := range rows {
		fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	tw.Flush()
}

func isTTY(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

func stdin() *os.File { return os.Stdin }

var (
	bold  = color("1")
	dim   = color("2")
	green = color("32")
	red   = color("31")
	cyan  = color("36")
	yell  = color("33")
)

func color(code string) func(string) string {
	return func(s string) string {
		if os.Getenv("NO_COLOR") != "" || !isTTY(os.Stdout) {
			return s
		}
		return "\033[" + code + "m" + s + "\033[0m"
	}
}

func statusColor(s string) string {
	switch s {
	case "active", "succeeded":
		return green(s)
	case "failed", "crashed":
		return red(s)
	case "building", "deploying", "queued", "running":
		return yell(s)
	}
	return dim(s)
}

// confirm asks y/N unless yes is set; it refuses in non-interactive sessions.
func confirm(prompt string, yes bool) error {
	if yes {
		return nil
	}
	if !isTTY(os.Stdin) {
		return errors.New("refusing without confirmation in a non-interactive session; pass --yes")
	}
	fmt.Fprintf(os.Stderr, "%s [y/N] ", prompt)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a == "y" || a == "yes" {
		return nil
	}
	return errors.New("cancelled")
}

// choose shows a numbered list and returns the chosen index.
func choose(prompt string, items []string) (int, error) {
	if len(items) == 0 {
		return -1, errors.New("nothing to choose from")
	}
	if len(items) == 1 {
		return 0, nil
	}
	if !isTTY(os.Stdin) {
		return -1, fmt.Errorf("%s: pass it as a flag in non-interactive sessions", strings.ToLower(prompt))
	}
	fmt.Fprintln(os.Stderr, bold(prompt))
	for i, it := range items {
		fmt.Fprintf(os.Stderr, "  %2d) %s\n", i+1, it)
	}
	fmt.Fprint(os.Stderr, "> ")
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	n, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || n < 1 || n > len(items) {
		return -1, errors.New("invalid choice")
	}
	return n - 1, nil
}

func openBrowser(url string) {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		c = exec.Command("open", url)
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		c = exec.Command("xdg-open", url)
	}
	_ = c.Start()
}

func versionCmd() *cobra.Command {
	return &cobra.Command{Use: "version", Short: "Print the CLI version", Run: func(*cobra.Command, []string) {
		fmt.Println("servera", Version)
	}}
}
