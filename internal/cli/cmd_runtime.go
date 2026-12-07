package cli

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// ---- up --------------------------------------------------------------------------------------------------

func upCmd() *cobra.Command {
	var t targetFlags
	var detach, ci, asJSON, yes, newProject, noGitignore, pathAsRoot, verbose bool
	var message, name, workspace string
	c := &cobra.Command{Use: "up [PATH]", Short: "Upload and deploy a directory", Args: cobra.MaximumNArgs(1),
		Long: "Packs PATH (default: the current directory) honouring .gitignore, uploads it and builds it\n" +
			"(Dockerfile if present, otherwise Railpack). Without --ci it keeps streaming the service's\n" +
			"logs after the deployment is live; press Ctrl-C to stop watching (the service keeps running).",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			_ = pathAsRoot // PATH is always the archive root in Servera
			_ = yes
			if asJSON {
				ci = true
			}
			if newProject {
				if err := createAndLink(ctx, dir, name, workspace); err != nil {
					return err
				}
			}
			tg, err := resolve(ctx, t, true)
			if err != nil {
				return err
			}
			info := func(format string, a ...any) {
				if !asJSON {
					fmt.Fprintf(os.Stderr, format, a...)
				}
			}
			info("Packing %s …\n", dir)
			archive, files, err := packDirectory(dir, !noGitignore)
			if err != nil {
				return err
			}
			if verbose {
				info("Archive: %d files, %s, sha256 %x\n", files, humanBytes(len(archive)), sha256.Sum256(archive))
			}
			info("Uploading %d files (%s) to %s/%s …\n", files, humanBytes(len(archive)), tg.project.Name, tg.service.Service.Name)
			d, err := uploadArchive(ctx, tg, archive, message)
			if err != nil {
				return err
			}
			if detach {
				if asJSON {
					return printJSON(d)
				}
				info("Deployment %s queued\nBuild logs: servera logs -b %s\n", d.ID, d.ID)
				return nil
			}
			info("Deployment %s queued\n", d.ID)
			final, err := followBuild(ctx, tg.client, d.ID, asJSON)
			if err != nil {
				return err
			}
			if asJSON {
				raw, _ := json.Marshal(map[string]any{"deploymentId": d.ID, "status": final.Status, "statusDetail": final.StatusDetail,
					"service": tg.service.Service.Name, "environment": tg.env.Name, "project": tg.project.Name})
				fmt.Println(string(raw))
			}
			if final.Status != "active" {
				if final.StatusDetail != "" {
					info("%s\n", red("✖ "+final.StatusDetail))
				}
				return &exitError{code: 1}
			}
			info("%s\n", green("✔ Deployed"))
			if ci || !isTTY(os.Stdout) {
				return nil
			}
			info("%s\n", dim("Streaming logs (Ctrl-C to stop watching; the service keeps running)"))
			_ = tg.client.Stream(ctx, "/services/"+tg.service.Service.ID+"/logs"+q("environment", tg.env.ID, "tail", "50"), func(ev string, data []byte) bool {
				if ev == "logs" {
					var ls []LogLine
					if json.Unmarshal(data, &ls) == nil {
						for _, l := range ls {
							printLog(l, false)
						}
					}
				}
				return ev != "error"
			})
			return nil
		}}
	addTargetFlags(c, &t, true)
	c.Flags().BoolVarP(&detach, "detach", "d", false, "Return once the deployment is queued")
	c.Flags().BoolVar(&detach, "no-wait", false, "Alias of --detach")
	c.Flags().BoolVarP(&ci, "ci", "c", false, "Stream build logs, then exit")
	c.Flags().StringVarP(&message, "message", "m", "", "Deployment message")
	c.Flags().BoolVar(&asJSON, "json", false, "Build logs as NDJSON and a final JSON result (implies --ci)")
	c.Flags().BoolVarP(&yes, "yes", "y", false, "Accept defaults; never prompt")
	c.Flags().BoolVar(&newProject, "new", false, "Create a new project and service for this directory and link it")
	c.Flags().StringVar(&name, "name", "", "Name of the project created with --new (default: directory name)")
	c.Flags().StringVarP(&workspace, "workspace", "w", "", "Workspace for the project created with --new")
	c.Flags().BoolVar(&noGitignore, "no-gitignore", false, "Upload ignored files too (only .git is skipped)")
	c.Flags().BoolVar(&pathAsRoot, "path-as-root", false, "Use PATH as the archive root (always the case in Servera)")
	c.Flags().BoolVar(&verbose, "verbose", false, "Print archive details")
	return c
}

// createAndLink creates a project with one empty service named after dir and links the
// current directory to both (servera up --new).
func createAndLink(ctx context.Context, dir, name, workspace string) error {
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	cl, err := NewClient(cfg)
	if err != nil {
		return err
	}
	abs, _ := filepath.Abs(dir)
	svcName := baseName(abs)
	if name == "" {
		name = svcName
	}
	body := map[string]any{"name": name}
	if workspace != "" {
		me, err := whoami(ctx, cl)
		if err != nil {
			return err
		}
		for _, w := range me.Workspaces {
			if w.ID == workspace || strings.EqualFold(w.Name, workspace) {
				body["workspaceId"] = w.ID
			}
		}
		if body["workspaceId"] == nil {
			return fmt.Errorf("workspace %q not found", workspace)
		}
	}
	var res struct {
		Project     Project     `json:"project"`
		Environment Environment `json:"environment"`
	}
	if err := cl.Do(ctx, http.MethodPost, "/projects", body, &res); err != nil {
		return err
	}
	var sv Service
	if err := cl.Do(ctx, http.MethodPost, "/projects/"+res.Project.ID+"/services", map[string]any{"name": svcName, "source": nil}, &sv); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Created project %s with service %s\n", bold(res.Project.Name), bold(sv.Name))
	return saveLink(cfg, Link{ProjectID: res.Project.ID, ProjectName: res.Project.Name, EnvironmentID: res.Environment.ID,
		EnvironmentName: res.Environment.Name, ServiceID: sv.ID, ServiceName: sv.Name})
}

// packDirectory archives dir as tar.gz. In a Git repository it includes exactly what Git
// would (tracked + untracked, honouring .gitignore); otherwise it skips .git, node_modules
// and patterns in .serveraignore / .gitignore.
func packDirectory(dir string, honourIgnore bool) ([]byte, int, error) {
	var files []string
	var err error
	if honourIgnore {
		if files, err = gitFiles(dir); err != nil {
			files, err = walkFiles(dir, true)
		}
	} else {
		files, err = walkFiles(dir, false)
	}
	if err != nil {
		return nil, 0, err
	}
	sort.Strings(files)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	n := 0
	for _, rel := range files {
		full := filepath.Join(dir, rel)
		info, err := os.Lstat(full)
		if err != nil || info.IsDir() {
			continue
		}
		link := ""
		if info.Mode()&fs.ModeSymlink != 0 {
			if link, err = os.Readlink(full); err != nil {
				continue
			}
		} else if !info.Mode().IsRegular() {
			continue
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return nil, 0, err
		}
		hdr.Name = filepath.ToSlash(rel)
		hdr.Uname, hdr.Gname, hdr.Uid, hdr.Gid = "", "", 0, 0
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, 0, err
		}
		if link == "" {
			f, err := os.Open(full)
			if err != nil {
				return nil, 0, err
			}
			_, err = io.Copy(tw, f)
			f.Close()
			if err != nil {
				return nil, 0, err
			}
		}
		n++
	}
	if err := tw.Close(); err != nil {
		return nil, 0, err
	}
	if err := gz.Close(); err != nil {
		return nil, 0, err
	}
	if n == 0 {
		return nil, 0, errors.New("nothing to upload")
	}
	return buf.Bytes(), n, nil
}

func gitFiles(dir string) ([]string, error) {
	cmd := exec.Command("git", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

func walkFiles(dir string, honourIgnore bool) ([]string, error) {
	var patterns []string
	names := []string{".serveraignore", ".gitignore", ".dockerignore"}
	if !honourIgnore {
		names = nil
	}
	for _, name := range names {
		if raw, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			for _, l := range strings.Split(string(raw), "\n") {
				if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") && !strings.HasPrefix(l, "!") {
					patterns = append(patterns, strings.Trim(l, "/"))
				}
			}
		}
	}
	ignored := func(rel string) bool {
		base := filepath.Base(rel)
		if base == ".git" || honourIgnore && base == "node_modules" {
			return true
		}
		for _, p := range patterns {
			if ok, _ := filepath.Match(p, base); ok {
				return true
			}
			if ok, _ := filepath.Match(p, rel); ok {
				return true
			}
		}
		return false
	}
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if rel == "." {
			return nil
		}
		if ignored(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			files = append(files, rel)
		}
		return nil
	})
	return files, err
}

func humanBytes(n int) string {
	switch {
	case n > 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n > 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// followBuild streams a deployment's build and deploy logs until it reaches a final state.
func followBuild(ctx context.Context, cl *Client, depID string, asJSON bool) (*Deployment, error) {
	var last Deployment
	err := cl.Stream(ctx, "/deployments/"+depID+"/logs", func(ev string, data []byte) bool {
		switch ev {
		case "logs":
			var lines []LogLine
			if json.Unmarshal(data, &lines) == nil {
				for _, l := range lines {
					printLog(l, asJSON)
				}
			}
		case "deployment":
			_ = json.Unmarshal(data, &last)
		case "end":
			return false
		}
		return true
	})
	return &last, err
}

func printLog(l LogLine, asJSON bool) {
	if asJSON {
		raw, _ := json.Marshal(l)
		fmt.Println(string(raw))
		return
	}
	line := l.Line
	if l.Stream == "stderr" {
		line = red(line)
	}
	fmt.Println(line)
}

// ---- logs --------------------------------------------------------------------------------------------------

func logsCmd() *cobra.Command {
	var t targetFlags
	var build, deploy, latest, asJSON, httpLogs bool
	var lines int
	var filter, since, until, method, status, path, requestID string
	c := &cobra.Command{Use: "logs [DEPLOYMENT_ID]", Short: "View build or deploy logs (streams unless --lines, --since or --until is given)", Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			var from, to time.Time
			var err error
			if since != "" {
				if from, err = parseTime(since); err != nil {
					return err
				}
			}
			if until != "" {
				if to, err = parseTime(until); err != nil {
					return err
				}
			}
			match := func(l LogLine) bool {
				if filter != "" && !strings.Contains(strings.ToLower(l.Line), strings.ToLower(filter)) {
					return false
				}
				if !from.IsZero() && l.TS.Before(from) || !to.IsZero() && l.TS.After(to) {
					return false
				}
				return true
			}
			stream := !cmd.Flags().Changed("lines") && since == "" && until == ""
			if httpLogs {
				tg, err := resolve(ctx, t, true)
				if err != nil {
					return err
				}
				return followHTTPLogs(ctx, tg, httpLogQuery{lines: lines, since: since, until: until, method: method, status: status, path: path, requestID: requestID, filter: filter}, stream, asJSON)
			}
			if build || len(args) == 1 && !deploy {
				// Build (and deploy-step) logs of one deployment.
				var cl *Client
				depID := ""
				if len(args) == 1 {
					if cl, err = apiClient(); err != nil {
						return err
					}
					depID = args[0]
				} else {
					tg, err := resolve(ctx, t, true)
					if err != nil {
						return err
					}
					deps, err := listDeployments(ctx, tg, 1)
					if err != nil {
						return err
					}
					if len(deps) == 0 {
						return errors.New("no deployments yet")
					}
					cl, depID = tg.client, deps[0].ID
				}
				if !stream {
					all, err := deploymentLogLines(ctx, cl, depID)
					if err != nil {
						return err
					}
					kept := []LogLine{}
					for _, l := range all {
						if match(l) {
							kept = append(kept, l)
						}
					}
					if lines > 0 && len(kept) > lines {
						kept = kept[len(kept)-lines:]
					}
					for _, l := range kept {
						printLog(l, asJSON)
					}
					return nil
				}
				return cl.Stream(ctx, "/deployments/"+depID+"/logs", func(ev string, data []byte) bool {
					switch ev {
					case "logs":
						var ls []LogLine
						if json.Unmarshal(data, &ls) == nil {
							for _, l := range ls {
								if match(l) {
									printLog(l, asJSON)
								}
							}
						}
					case "end":
						return false
					}
					return true
				})
			}
			tg, err := resolve(ctx, t, true)
			if err != nil {
				return err
			}
			if latest {
				// Deploy logs of the newest deployment, even while it builds or after it failed.
				deps, err := listDeployments(ctx, tg, 1)
				if err != nil || len(deps) == 0 {
					return errors.New("no deployments yet")
				}
				return logsCmdFor(ctx, tg.client, deps[0].ID, match, asJSON)
			}
			n := lines
			if n <= 0 {
				n = 200
			}
			if !stream {
				var res struct {
					Lines []LogLine `json:"lines"`
				}
				tail := n
				if filter != "" || since != "" || until != "" {
					tail = 5000 // filter a larger window, then cut to --lines
				}
				if err := tg.client.Do(ctx, http.MethodGet, "/services/"+tg.service.Service.ID+"/logs"+q("environment", tg.env.ID, "follow", "false", "tail", strconv.Itoa(tail)), nil, &res); err != nil {
					return err
				}
				sort.SliceStable(res.Lines, func(i, j int) bool { return res.Lines[i].TS.Before(res.Lines[j].TS) })
				kept := []LogLine{}
				for _, l := range res.Lines {
					if match(l) {
						kept = append(kept, l)
					}
				}
				if len(kept) > n {
					kept = kept[len(kept)-n:]
				}
				for _, l := range kept {
					printLog(l, asJSON)
				}
				return nil
			}
			return tg.client.Stream(ctx, "/services/"+tg.service.Service.ID+"/logs"+q("environment", tg.env.ID, "tail", strconv.Itoa(n)), func(ev string, data []byte) bool {
				switch ev {
				case "logs":
					var ls []LogLine
					if json.Unmarshal(data, &ls) == nil {
						for _, l := range ls {
							if match(l) {
								printLog(l, asJSON)
							}
						}
					}
				case "error":
					fmt.Fprintln(os.Stderr, red(string(data)))
					return false
				}
				return true
			})
		}}
	addTargetFlags(c, &t, true)
	c.Flags().BoolVarP(&deploy, "deployment", "d", false, "Deploy (runtime) logs (default)")
	c.Flags().BoolVarP(&build, "build", "b", false, "Build logs of the latest (or given) deployment")
	c.Flags().BoolVar(&latest, "latest", false, "Logs of the newest deployment, even if it is building or failed")
	c.Flags().IntVarP(&lines, "lines", "n", 0, "Fetch this many lines and exit instead of streaming")
	c.Flags().StringVarP(&filter, "filter", "f", "", "Only lines containing this text (case-insensitive)")
	c.Flags().StringVarP(&since, "since", "S", "", "Start time: RFC 3339 or a duration ago (30m, 2h)")
	c.Flags().StringVarP(&until, "until", "U", "", "End time: RFC 3339 or a duration ago")
	c.Flags().BoolVar(&asJSON, "json", false, "Output JSON lines")
	c.Flags().BoolVar(&httpLogs, "http", false, "HTTP request logs from the edge proxy")
	c.Flags().StringVar(&method, "method", "", "HTTP logs: only this method (GET, POST…)")
	c.Flags().StringVar(&status, "status", "", "HTTP logs: status filter (404, 5xx, >=400, 500..599)")
	c.Flags().StringVar(&path, "path", "", "HTTP logs: path contains this text")
	c.Flags().StringVar(&requestID, "request-id", "", "HTTP logs: one request (X-Request-Id)")
	c.MarkFlagsMutuallyExclusive("http", "build")
	return c
}

type httpLogQuery struct {
	lines                                                 int
	since, until, method, status, path, requestID, filter string
}

type httpLogEntry struct {
	TS         time.Time `json:"ts"`
	Node       string    `json:"node"`
	Host       string    `json:"host"`
	Method     string    `json:"method"`
	Path       string    `json:"path"`
	Status     int       `json:"status"`
	DurationMS float64   `json:"durationMs"`
	Bytes      int64     `json:"bytes"`
	ClientIP   string    `json:"clientIp"`
	UserAgent  string    `json:"userAgent"`
	RequestID  string    `json:"requestId"`
}

func fetchHTTPLogs(ctx context.Context, tg *target, hq httpLogQuery, since string, limit int) ([]httpLogEntry, error) {
	var res struct {
		Entries  []httpLogEntry `json:"entries"`
		Warnings []string       `json:"warnings"`
	}
	err := tg.client.Do(ctx, http.MethodGet, "/services/"+tg.service.Service.ID+"/http-logs"+q("environment", tg.env.ID, "limit", strconv.Itoa(limit),
		"since", since, "until", hq.until, "method", hq.method, "status", hq.status, "path", hq.path, "requestId", hq.requestID), nil, &res)
	for _, w := range res.Warnings {
		fmt.Fprintln(os.Stderr, yell("warning: "+w))
	}
	return res.Entries, err
}

func printHTTPLog(e httpLogEntry, asJSON bool) {
	if asJSON {
		raw, _ := json.Marshal(e)
		fmt.Println(string(raw))
		return
	}
	st := strconv.Itoa(e.Status)
	switch {
	case e.Status >= 500:
		st = red(st)
	case e.Status >= 400:
		st = yell(st)
	default:
		st = green(st)
	}
	fmt.Printf("%s %-6s %s %s %s %s\n", dim(e.TS.Local().Format("2006-01-02 15:04:05.000")), e.Method, st, e.Path,
		dim(fmt.Sprintf("%.0fms %s", e.DurationMS, humanBytes(int(e.Bytes)))), dim(e.RequestID))
}

// followHTTPLogs prints matching requests oldest first; when streaming it polls for new ones.
func followHTTPLogs(ctx context.Context, tg *target, hq httpLogQuery, stream, asJSON bool) error {
	n := hq.lines
	if n <= 0 {
		n = 100
	}
	match := func(e httpLogEntry) bool {
		return hq.filter == "" || strings.Contains(strings.ToLower(e.Path+" "+e.UserAgent+" "+e.ClientIP), strings.ToLower(hq.filter))
	}
	entries, err := fetchHTTPLogs(ctx, tg, hq, hq.since, n)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	last := time.Time{}
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		seen[e.TS.String()+e.RequestID] = true
		if e.TS.After(last) {
			last = e.TS
		}
		if match(e) {
			printHTTPLog(e, asJSON)
		}
	}
	if !stream {
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(2 * time.Second):
		}
		from := last
		if from.IsZero() {
			from = time.Now().Add(-5 * time.Second)
		}
		entries, err := fetchHTTPLogs(ctx, tg, hq, from.Format(time.RFC3339Nano), 1000)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			fmt.Fprintln(os.Stderr, red(err.Error()))
			continue
		}
		for i := len(entries) - 1; i >= 0; i-- {
			e := entries[i]
			k := e.TS.String() + e.RequestID
			if seen[k] {
				continue
			}
			seen[k] = true
			if e.TS.After(last) {
				last = e.TS
			}
			if match(e) {
				printHTTPLog(e, asJSON)
			}
		}
	}
}

// logsCmdFor prints the build and deploy log of a deployment so far.
func logsCmdFor(ctx context.Context, cl *Client, depID string, match func(LogLine) bool, asJSON bool) error {
	all, err := deploymentLogLines(ctx, cl, depID)
	if err != nil {
		return err
	}
	for _, l := range all {
		if match(l) {
			printLog(l, asJSON)
		}
	}
	return nil
}

// ---- variables ----------------------------------------------------------------------------------------------

type variablesResponse struct {
	Variables []struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	} `json:"variables"`
	Resolved map[string]string `json:"resolved"`
	Warnings []string          `json:"warnings"`
}

func variableCmd() *cobra.Command {
	var t targetFlags
	var kv, asJSON, skipDeploys, fromStdin bool
	list := func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, true)
		if err != nil {
			return err
		}
		var res variablesResponse
		if err := tg.client.Do(cmd.Context(), http.MethodGet, "/services/"+tg.service.Service.ID+"/variables"+tg.envQ(), nil, &res); err != nil {
			return err
		}
		keys := make([]string, 0, len(res.Resolved))
		for k := range res.Resolved {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		switch {
		case asJSON:
			return printJSON(res.Resolved)
		case kv:
			for _, k := range keys {
				fmt.Printf("%s=%s\n", k, res.Resolved[k])
			}
		default:
			own := map[string]bool{}
			for _, v := range res.Variables {
				own[v.Key] = true
			}
			rows := [][]string{{dim("NAME"), dim("VALUE")}}
			for _, k := range keys {
				v := res.Resolved[k]
				if len(v) > 60 {
					v = v[:57] + "…"
				}
				name := k
				if !own[k] {
					name = dim(k)
				}
				rows = append(rows, []string{name, v})
			}
			table(rows)
			for _, w := range res.Warnings {
				fmt.Fprintln(os.Stderr, yell("warning: "+w))
			}
		}
		return nil
	}
	redeploy := func(ctx context.Context, tg *target) {
		if skipDeploys {
			return
		}
		if d, err := redeployLatest(ctx, tg); err == nil && d != nil {
			fmt.Fprintln(os.Stderr, "Redeploying to apply the change (use --skip-deploys to skip)")
		}
	}
	c := &cobra.Command{Use: "variable", Aliases: []string{"variables", "vars", "var"}, Short: "Manage variables", RunE: list}
	ls := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List variables (resolved values)", RunE: list}
	set := &cobra.Command{Use: "set KEY=VALUE... | KEY --stdin", Short: "Set variables", Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			tg, err := resolve(cmd.Context(), t, true)
			if err != nil {
				return err
			}
			m := map[string]string{}
			if fromStdin {
				if len(args) != 1 {
					return errors.New("--stdin takes exactly one KEY")
				}
				raw, err := io.ReadAll(os.Stdin)
				if err != nil {
					return err
				}
				m[args[0]] = strings.TrimRight(string(raw), "\n")
			} else {
				for _, a := range args {
					k, v, ok := strings.Cut(a, "=")
					if !ok {
						return fmt.Errorf("%q must be KEY=VALUE", a)
					}
					m[k] = v
				}
			}
			if err := tg.client.Do(cmd.Context(), http.MethodPatch, "/services/"+tg.service.Service.ID+"/variables"+tg.envQ(), map[string]any{"set": m}, nil); err != nil {
				return err
			}
			keys := make([]string, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			if asJSON {
				_ = printJSON(map[string]any{"set": keys})
			} else {
				fmt.Println("Set", strings.Join(keys, ", "))
			}
			redeploy(cmd.Context(), tg)
			return nil
		}}
	set.Flags().BoolVar(&fromStdin, "stdin", false, "Read the value of KEY from stdin")
	del := &cobra.Command{Use: "delete KEY...", Aliases: []string{"rm", "remove"}, Short: "Delete variables", Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			tg, err := resolve(cmd.Context(), t, true)
			if err != nil {
				return err
			}
			if err := tg.client.Do(cmd.Context(), http.MethodPatch, "/services/"+tg.service.Service.ID+"/variables"+tg.envQ(), map[string]any{"remove": args}, nil); err != nil {
				return err
			}
			if asJSON {
				_ = printJSON(map[string]any{"deleted": args})
			} else {
				fmt.Println("Deleted", strings.Join(args, ", "))
			}
			redeploy(cmd.Context(), tg)
			return nil
		}}
	for _, sc := range []*cobra.Command{c, ls, set, del} {
		if sc != c {
			addTargetFlags(sc, &t, true)
		}
		sc.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	}
	addTargetFlags(c, &t, true)
	for _, sc := range []*cobra.Command{c, ls} {
		sc.Flags().BoolVarP(&kv, "kv", "k", false, "KEY=VALUE format with raw values")
	}
	for _, sc := range []*cobra.Command{set, del} {
		sc.Flags().BoolVar(&skipDeploys, "skip-deploys", false, "Do not redeploy the service")
	}
	c.AddCommand(ls, set, del)
	return c
}

// redeployLatest re-runs the latest deployment (same source, current variables). It does
// nothing when the service was never deployed.
func redeployLatest(ctx context.Context, tg *target) (*Deployment, error) {
	deps, err := listDeployments(ctx, tg, 1)
	if err != nil || len(deps) == 0 {
		return nil, err
	}
	var d Deployment
	return &d, tg.client.Do(ctx, http.MethodPost, "/deployments/"+deps[0].ID+"/redeploy", nil, &d)
}

// ---- run / shell ------------------------------------------------------------------------------------------------

func serviceEnv(cmd *cobra.Command, t targetFlags) ([]string, *target, error) {
	tg, err := resolve(cmd.Context(), t, true)
	if err != nil {
		return nil, nil, err
	}
	var res variablesResponse
	if err := tg.client.Do(cmd.Context(), http.MethodGet, "/services/"+tg.service.Service.ID+"/variables"+tg.envQ(), nil, &res); err != nil {
		return nil, nil, err
	}
	env := os.Environ()
	for k, v := range res.Resolved {
		env = append(env, k+"="+v)
	}
	return env, tg, nil
}

func runCmd() *cobra.Command {
	var t targetFlags
	c := &cobra.Command{Use: "run [flags] -- COMMAND [ARGS...]", Aliases: []string{"local"}, Short: "Run a local command with the service's variables",
		Args: cobra.MinimumNArgs(1), DisableFlagParsing: false,
		RunE: func(cmd *cobra.Command, args []string) error {
			env, _, err := serviceEnv(cmd, t)
			if err != nil {
				return err
			}
			return runChild(args, env)
		}}
	addTargetFlags(c, &t, true)
	c.Flags().SetInterspersed(false) // flags after the command belong to the command
	return c
}

func runChild(args, env []string) error {
	p := exec.Command(args[0], args[1:]...)
	p.Env, p.Stdin, p.Stdout, p.Stderr = env, os.Stdin, os.Stdout, os.Stderr
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	if err := p.Start(); err != nil {
		return err
	}
	go func() {
		for s := range sig {
			_ = p.Process.Signal(s)
		}
	}()
	err := p.Wait()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return &exitError{code: ee.ExitCode()}
	}
	return err
}

func shellCmd() *cobra.Command {
	var t targetFlags
	var silent bool
	c := &cobra.Command{Use: "shell", Short: "Open a local shell with the service's variables", RunE: func(cmd *cobra.Command, _ []string) error {
		env, tg, err := serviceEnv(cmd, t)
		if err != nil {
			return err
		}
		sh := os.Getenv("SHELL")
		if sh == "" {
			sh = "/bin/sh"
		}
		if !silent {
			fmt.Fprintf(os.Stderr, "Entering a shell with the variables of %s (%s). Type exit to leave.\n", bold(tg.service.Service.Name), tg.env.Name)
		}
		return runChild([]string{sh}, append(env, "SERVERA_SHELL=1"))
	}}
	addTargetFlags(c, &t, true)
	c.Flags().BoolVar(&silent, "silent", false, "No banner")
	return c
}

// ---- ssh / connect (remote, interactive) ---------------------------------------------------------------------------

type execMsg struct {
	Type    string `json:"type"`
	Data    string `json:"data,omitempty"`
	Cols    uint   `json:"cols,omitempty"`
	Rows    uint   `json:"rows,omitempty"`
	Code    int    `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// remoteExec opens an interactive session in a service container through the control plane.
func remoteExec(ctx context.Context, tg *target, mode string, command []string) error {
	tty := isTTY(os.Stdin) && isTTY(os.Stdout)
	cols, rows := 80, 24
	if tty {
		if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 && h > 0 {
			cols, rows = w, h
		}
	}
	params := url.Values{"environment": {tg.env.ID}, "mode": {mode}, "cols": {strconv.Itoa(cols)}, "rows": {strconv.Itoa(rows)}}
	if !tty {
		params.Set("tty", "0")
	}
	if len(command) > 0 {
		raw, _ := json.Marshal(command)
		params.Set("cmd", string(raw))
	}
	u := strings.Replace(tg.client.URL, "http", "ws", 1) + "/api/v1/services/" + tg.service.Service.ID + "/exec?" + params.Encode()
	ws, resp, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + tg.client.Token}}})
	if err != nil {
		if resp != nil && resp.Body != nil {
			raw, _ := io.ReadAll(resp.Body)
			var e struct {
				Error string `json:"error"`
			}
			if json.Unmarshal(raw, &e) == nil && e.Error != "" {
				return errors.New(e.Error)
			}
		}
		return err
	}
	ws.SetReadLimit(16 << 20)
	defer ws.CloseNow()
	if tty {
		old, err := term.MakeRaw(int(os.Stdin.Fd()))
		if err == nil {
			defer term.Restore(int(os.Stdin.Fd()), old)
		}
		resizeCtx, stopResize := context.WithCancel(ctx)
		defer stopResize()
		winch := watchResize(resizeCtx)
		go func() {
			for range winch {
				if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 && h > 0 {
					_ = wsjson.Write(ctx, ws, execMsg{Type: "resize", Cols: uint(w), Rows: uint(h)})
				}
			}
		}()
	}
	go func() {
		r := bufio.NewReader(os.Stdin)
		buf := make([]byte, 32*1024)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				if werr := wsjson.Write(ctx, ws, execMsg{Type: "stdin", Data: base64.StdEncoding.EncodeToString(buf[:n])}); werr != nil {
					return
				}
			}
			if err != nil {
				_ = wsjson.Write(ctx, ws, execMsg{Type: "eof"})
				return
			}
		}
	}()
	for {
		var m execMsg
		if err := wsjson.Read(ctx, ws, &m); err != nil {
			return nil
		}
		switch m.Type {
		case "stdout", "stderr":
			data, _ := base64.StdEncoding.DecodeString(m.Data)
			if m.Type == "stderr" {
				_, _ = os.Stderr.Write(data)
			} else {
				_, _ = os.Stdout.Write(data)
			}
		case "exit":
			if m.Code != 0 {
				return &exitError{code: m.Code}
			}
			return nil
		case "error":
			return errors.New(m.Message)
		}
	}
}

func sshCmd() *cobra.Command {
	var t targetFlags
	c := &cobra.Command{Use: "ssh [COMMAND...]", Short: "Open a shell (or run a command) inside a running service", RunE: func(cmd *cobra.Command, args []string) error {
		tg, err := resolve(cmd.Context(), t, true)
		if err != nil {
			return err
		}
		if len(args) > 0 {
			return remoteExec(cmd.Context(), tg, "cmd", args)
		}
		return remoteExec(cmd.Context(), tg, "shell", nil)
	}}
	addTargetFlags(c, &t, true)
	c.Flags().SetInterspersed(false)
	return c
}

func connectCmd() *cobra.Command {
	var t targetFlags
	c := &cobra.Command{Use: "connect [SERVICE]", Short: "Open a database shell (psql, mysql, valkey-cli, mongosh) inside the database container", Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				t.service = args[0]
			}
			tg, err := resolve(cmd.Context(), t, false)
			if err != nil {
				return err
			}
			if t.service == "" {
				svcs, err := tg.client.Canvas(cmd.Context(), tg.project.ID, tg.env.ID)
				if err != nil {
					return err
				}
				var dbs []CanvasService
				names := []string{}
				for _, s := range svcs {
					if s.Service.Kind == "database" {
						dbs = append(dbs, s)
						names = append(names, s.Service.Name)
					}
				}
				i, err := choose("Select a database", names)
				if err != nil {
					return err
				}
				tg.service = &dbs[i]
			} else if tg, err = resolve(cmd.Context(), t, true); err != nil {
				return err
			}
			return remoteExec(cmd.Context(), tg, "db", nil)
		}}
	addTargetFlags(c, &t, false)
	return c
}

// ---- backups, PITR, nodes (Servera extras) ---------------------------------------------------------------------------

func backupCmd() *cobra.Command {
	var t targetFlags
	var asJSON, base, yes bool
	c := &cobra.Command{Use: "backup", Aliases: []string{"backups"}, Short: "List, create and restore database backups"}
	list := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List backups", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, true)
		if err != nil {
			return err
		}
		var bs []map[string]any
		if err := tg.client.Do(cmd.Context(), http.MethodGet, "/services/"+tg.service.Service.ID+"/backups"+tg.envQ(), nil, &bs); err != nil {
			return err
		}
		if asJSON {
			return printJSON(bs)
		}
		rows := [][]string{{dim("ID"), dim("KIND"), dim("TRIGGER"), dim("STATUS"), dim("OFF-SITE"), dim("SIZE"), dim("CREATED")}}
		for _, b := range bs {
			size, _ := b["sizeBytes"].(float64)
			rows = append(rows, []string{fmt.Sprint(b["id"]), fmt.Sprint(b["kind"]), fmt.Sprint(b["trigger"]), statusColor(fmt.Sprint(b["status"])),
				fmt.Sprint(b["offsiteStatus"]), humanBytes(int(size)), ago(fmt.Sprint(b["createdAt"]))})
		}
		table(rows)
		return nil
	}}
	create := &cobra.Command{Use: "create", Short: "Back up now", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, true)
		if err != nil {
			return err
		}
		path := "/services/" + tg.service.Service.ID + "/backups"
		if base {
			path = "/services/" + tg.service.Service.ID + "/base-backups"
		}
		var b map[string]any
		if err := tg.client.Do(cmd.Context(), http.MethodPost, path+q("environment", tg.env.ID, "wait", "true"), nil, &b); err != nil {
			return err
		}
		if asJSON {
			return printJSON(b)
		}
		fmt.Printf("Backup %s: %s (%s)\n", b["id"], b["status"], humanBytes(int(b["sizeBytes"].(float64))))
		return nil
	}}
	create.Flags().BoolVar(&base, "base", false, "Physical base backup for point-in-time recovery (Postgres)")
	restore := &cobra.Command{Use: "restore BACKUP_ID", Short: "Restore a backup into the database (a safety backup is taken first)", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := LoadConfig()
			if err != nil {
				return err
			}
			cl, err := NewClient(cfg)
			if err != nil {
				return err
			}
			if err := confirm("Replace the database contents with backup "+args[0]+"?", yes); err != nil {
				return err
			}
			if err := cl.Do(cmd.Context(), http.MethodPost, "/backups/"+args[0]+"/restore", nil, nil); err != nil {
				return err
			}
			fmt.Println("Restored", args[0])
			return nil
		}}
	restore.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation")
	for _, sc := range []*cobra.Command{list, create} {
		addTargetFlags(sc, &t, true)
		sc.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	}
	drill := &cobra.Command{Use: "drill", Short: "Restore the latest backup into a throwaway database and verify it (production is untouched)", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, true)
		if err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Running a restore drill (this restores the whole backup; large databases take a while) …")
		var d map[string]any
		if err := tg.client.Do(cmd.Context(), http.MethodPost, "/services/"+tg.service.Service.ID+"/backups/drills"+q("environment", tg.env.ID, "wait", "true"), nil, &d); err != nil {
			return err
		}
		if asJSON {
			return printJSON(d)
		}
		if d["status"] != "succeeded" {
			fmt.Println(red("✖ " + fmt.Sprint(d["detail"])))
			return &exitError{code: 1}
		}
		fmt.Printf("%s %s in %.1fs\n", green("✔"), d["detail"], d["durationMs"].(float64)/1000)
		return nil
	}}
	drills := &cobra.Command{Use: "drills", Short: "List restore drill results", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, true)
		if err != nil {
			return err
		}
		var ds []map[string]any
		if err := tg.client.Do(cmd.Context(), http.MethodGet, "/services/"+tg.service.Service.ID+"/backups/drills"+tg.envQ(), nil, &ds); err != nil {
			return err
		}
		if asJSON {
			return printJSON(ds)
		}
		rows := [][]string{{dim("STARTED"), dim("TRIGGER"), dim("STATUS"), dim("SOURCE"), dim("DETAIL")}}
		for _, d := range ds {
			rows = append(rows, []string{ago(fmt.Sprint(d["startedAt"])), fmt.Sprint(d["trigger"]), statusColor(fmt.Sprint(d["status"])), fmt.Sprint(d["source"]), truncate(fmt.Sprint(d["detail"]), 70)})
		}
		table(rows)
		return nil
	}}
	for _, sc := range []*cobra.Command{drill, drills} {
		addTargetFlags(sc, &t, true)
		sc.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	}
	c.AddCommand(list, create, restore, drill, drills)
	return c
}

func postgresCmd() *cobra.Command {
	var t targetFlags
	var at string
	c := &cobra.Command{Use: "postgres", Short: "Postgres features: point-in-time recovery"}
	pitr := &cobra.Command{Use: "pitr", Short: "Restore a Postgres service to a point in time, into a new service", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, true)
		if err != nil {
			return err
		}
		ts, err := parseTime(at)
		if err != nil {
			return err
		}
		var sv Service
		if err := tg.client.Do(cmd.Context(), http.MethodPost, "/services/"+tg.service.Service.ID+"/pitr"+tg.envQ(), map[string]string{"targetTime": ts.UTC().Format(time.RFC3339)}, &sv); err != nil {
			return err
		}
		fmt.Printf("Restoring into new service %s (deploying)\n", bold(sv.Name))
		return nil
	}}
	addTargetFlags(pitr, &t, true)
	pitr.Flags().StringVar(&at, "to", "", "Target time: RFC 3339 (2026-12-07T15:04:05Z) or relative (10m, 2h ago)")
	_ = pitr.MarkFlagRequired("to")
	pitr.AddCommand(pitrStatusCmd())
	c.AddCommand(pitr)
	return c
}

func parseTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	if d, err := time.ParseDuration(strings.TrimSpace(strings.TrimSuffix(s, " ago"))); err == nil {
		return time.Now().Add(-d), nil
	}
	return time.Time{}, fmt.Errorf("cannot parse time %q (use RFC 3339 or a duration like 15m)", s)
}

func nodeCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{Use: "node", Aliases: []string{"nodes"}, Short: "List the servers of this installation"}
	list := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List nodes", RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := LoadConfig()
		if err != nil {
			return err
		}
		cl, err := NewClient(cfg)
		if err != nil {
			return err
		}
		var ns []map[string]any
		if err := cl.Do(cmd.Context(), http.MethodGet, "/nodes", nil, &ns); err != nil {
			return err
		}
		if asJSON {
			return printJSON(ns)
		}
		rows := [][]string{{dim("NAME"), dim("ONLINE"), dim("SCHEDULABLE"), dim("WORKLOADS"), dim("MESH")}}
		for _, n := range ns {
			rows = append(rows, []string{fmt.Sprint(n["name"]), fmt.Sprint(n["online"]), fmt.Sprint(n["schedulable"]), fmt.Sprint(n["workloads"]), fmt.Sprintf("10.127.0.%v", n["meshIndex"])})
		}
		table(rows)
		return nil
	}}
	list.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	c.AddCommand(list)
	return c
}
