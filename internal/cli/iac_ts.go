package cli

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/evanw/esbuild/pkg/api"
)

// servera.ts: a TypeScript configuration compiled to the servera.json document (ADR 0014).
// esbuild bundles the file and its local imports, with "servera/config" served from the
// embedded SDK; goja runs the result. The code has no file system, network or process access
// apart from reading environment variables through secret().

//go:embed iac/sdk.js
var sdkSource string

//go:embed iac/servera-config.d.ts
var sdkTypes string

const tsEvalTimeout = 5 * time.Second

// evalServeraTS evaluates a servera.ts file for one environment.
func evalServeraTS(path, environment string) (iacDoc, error) {
	var doc iacDoc
	abs, err := filepath.Abs(path)
	if err != nil {
		return doc, err
	}
	sdk := api.Plugin{Name: "servera-config", Setup: func(b api.PluginBuild) {
		b.OnResolve(api.OnResolveOptions{Filter: `^servera/config$`}, func(api.OnResolveArgs) (api.OnResolveResult, error) {
			return api.OnResolveResult{Path: "servera/config", Namespace: "servera"}, nil
		})
		// Only local files and the SDK: packages (including Node built-ins such as fs) would
		// either fail at run time or bring code the sandbox cannot vouch for.
		b.OnResolve(api.OnResolveOptions{Filter: `^[^./]`}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			return api.OnResolveResult{}, fmt.Errorf("cannot import %q: servera.ts may import only local files and \"servera/config\"", args.Path)
		})
		b.OnLoad(api.OnLoadOptions{Filter: `.*`, Namespace: "servera"}, func(api.OnLoadArgs) (api.OnLoadResult, error) {
			return api.OnLoadResult{Contents: &sdkSource, Loader: api.LoaderJS}, nil
		})
	}}
	// The entry re-exports the user's default export and the SDK's converter.
	entry := fmt.Sprintf("import config from %q;\nimport { __toDocument } from \"servera/config\";\nexport const __document = (env) => __toDocument(config, env);\n", abs)
	res := api.Build(api.BuildOptions{
		Stdin:       &api.StdinOptions{Contents: entry, ResolveDir: filepath.Dir(abs), Sourcefile: "servera-entry.ts", Loader: api.LoaderTS},
		Bundle:      true,
		Write:       false,
		Format:      api.FormatIIFE,
		GlobalName:  "__servera_bundle",
		Platform:    api.PlatformNeutral,
		Target:      api.ES2017, // what goja runs; esbuild lowers newer syntax
		Plugins:     []api.Plugin{sdk},
		LogLevel:    api.LogLevelSilent,
		TreeShaking: api.TreeShakingTrue,
	})
	if len(res.Errors) > 0 {
		var msgs []string
		for _, e := range res.Errors {
			loc := ""
			if e.Location != nil {
				loc = fmt.Sprintf("%s:%d:%d: ", e.Location.File, e.Location.Line, e.Location.Column)
			}
			msgs = append(msgs, loc+e.Text)
		}
		return doc, fmt.Errorf("%s: %s", path, strings.Join(msgs, "; "))
	}
	if len(res.OutputFiles) == 0 {
		return doc, errors.New("esbuild produced no output")
	}

	vm := goja.New()
	vm.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	host := vm.NewObject()
	_ = host.Set("env", func(name string) any {
		if v, ok := os.LookupEnv(name); ok {
			return v
		}
		return nil
	})
	_ = vm.Set("__servera", host)
	console := vm.NewObject()
	logFn := func(call goja.FunctionCall) goja.Value {
		parts := make([]string, len(call.Arguments))
		for i, a := range call.Arguments {
			parts[i] = a.String()
		}
		fmt.Fprintln(os.Stderr, strings.Join(parts, " "))
		return goja.Undefined()
	}
	for _, k := range []string{"log", "info", "warn", "error"} {
		_ = console.Set(k, logFn)
	}
	_ = vm.Set("console", console)
	timer := time.AfterFunc(tsEvalTimeout, func() { vm.Interrupt("servera.ts took longer than 5s") })
	defer timer.Stop()

	if _, err := vm.RunScript(path, string(res.OutputFiles[0].Contents)); err != nil {
		return doc, jsError(path, err)
	}
	out, err := vm.RunString(fmt.Sprintf("JSON.stringify(__servera_bundle.__document(%q))", environment))
	if err != nil {
		return doc, jsError(path, err)
	}
	if err := json.Unmarshal([]byte(out.String()), &doc); err != nil {
		return doc, fmt.Errorf("%s: %w", path, err)
	}
	if doc.Services == nil {
		doc.Services = map[string]iacService{}
	}
	return doc, nil
}

func jsError(path string, err error) error {
	var ex *goja.Exception
	if errors.As(err, &ex) {
		return fmt.Errorf("%s: %s", path, strings.TrimPrefix(ex.Value().String(), "Error: "))
	}
	var intr *goja.InterruptedError
	if errors.As(err, &intr) {
		return fmt.Errorf("%s: %v", path, intr.Value())
	}
	return fmt.Errorf("%s: %w", path, err)
}
