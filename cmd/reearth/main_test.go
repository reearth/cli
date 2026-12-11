package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/reearth/cli/internal/cmdref"
	"github.com/reearth/cli/products/visualizer"
	"github.com/reearth/cli/sdk/app"
	"github.com/reearth/cli/sdk/build"
	"github.com/reearth/cli/sdk/cmdtree"
	"github.com/reearth/cli/sdk/config"
	"github.com/reearth/cli/sdk/envvar"
	"github.com/reearth/cli/sdk/envvar/envvartest"
	"github.com/reearth/cli/sdk/iostreams"
)

var (
	updateGolden = flag.Bool("update", false, "rewrite testdata/commands.json from the current command tree")
	referenceOut = flag.String("reference", "", "write the command reference to this file")
)

func newRoot(t *testing.T) *cobra.Command {
	t.Helper()
	dir := t.TempDir()
	envvartest.Fake(t, envvar.Map{
		"REEARTH_CONFIG_DIR": filepath.Join(dir, "config"),
		"REEARTH_CACHE_DIR":  filepath.Join(dir, "cache"),
		"REEARTH_DATA_DIR":   filepath.Join(dir, "data"),
	})
	o := options()
	ios, _, _, _ := iostreams.Test()
	root := app.NewRoot(app.NewFactory(o, ios), o)
	cmdtree.InitDefaults(root)
	return root
}

// TestCommandSurface pins every command, alias, argument and flag of the
// distributed binary, including the completion command and --version that
// cobra adds. A diff in testdata/commands.json shows reviewers what a change adds,
// renames or removes; renaming or removing breaks users' scripts.
// Run `make golden` after an intended change.
func TestCommandSurface(t *testing.T) {
	b, err := json.MarshalIndent(cmdtree.Walk(newRoot(t)), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	golden := filepath.Join("testdata", "commands.json")
	if *updateGolden {
		if err := os.WriteFile(golden, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run `make golden`)", err)
	}
	if !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), b) {
		t.Errorf("the command surface changed; review the diff of %s after running `make golden`", golden)
	}
}

// TestCommandReference renders the command reference published at
// cli.reearth.io. .github/workflows/pages.yml runs it on the latest release
// with -reference to write the page; `make reference` writes it for a look
// in the browser. Without -reference, it checks the page renders.
func TestCommandReference(t *testing.T) {
	cmds := cmdtree.Walk(newRoot(t))
	// The config command's Long names the config file, whose path differs
	// by machine (here, a temporary directory).
	for i := range cmds {
		cmds[i].Long = strings.ReplaceAll(cmds[i].Long, config.Path(), "the config file (`reearth config path` prints where it is)")
	}
	version := ""
	if !build.IsDev() {
		version = build.Version
	}
	b, err := cmdref.HTML(cmds, version)
	if err != nil {
		t.Fatal(err)
	}
	// The page is published: no path of this machine may show up on it.
	if tmp := filepath.Dir(config.Dir()); bytes.Contains(b, []byte(tmp)) {
		t.Errorf("the page contains the path %s", tmp)
	}
	// Every command needs its own anchor for the links to work.
	ids := map[string]bool{}
	for _, m := range regexp.MustCompile(` id="([^"]+)"`).FindAllSubmatch(b, -1) {
		if id := string(m[1]); ids[id] {
			t.Errorf("anchor %q is used twice", id)
		} else {
			ids[id] = true
		}
	}
	if *referenceOut != "" {
		if err := os.MkdirAll(filepath.Dir(*referenceOut), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(*referenceOut, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCommandDescriptions(t *testing.T) {
	for _, err := range cmdtree.Lint(cmdtree.Walk(newRoot(t))) {
		t.Error(err)
	}
}

// TestSkillSearches checks that the searches product skills tell agents to
// run find the commands they mean.
func TestSkillSearches(t *testing.T) {
	dir := t.TempDir()
	envvartest.Fake(t, envvar.Map{
		"REEARTH_CONFIG_DIR": filepath.Join(dir, "config"),
		"REEARTH_CACHE_DIR":  filepath.Join(dir, "cache"),
		"REEARTH_DATA_DIR":   filepath.Join(dir, "data"),
	})
	want := map[string]string{
		"validate a plugin":       "reearth visualizer plugin validate",
		"zip a plugin for upload": "reearth visualizer plugin pack",
	}
	var found int
	for _, s := range (visualizer.Product{}).Skills() {
		for _, m := range regexp.MustCompile("`reearth search \"([^\"]+)\"`").FindAllStringSubmatch(s.Content, -1) {
			found++
			cmd, ok := want[m[1]]
			if !ok {
				t.Errorf("%s: no expected command for the search %q; add it to this test", s.Name, m[1])
				continue
			}
			ios, _, out, _ := iostreams.Test()
			o := options()
			code := app.Execute(app.NewFactory(o, ios), o, []string{"search", m[1], "--jq", ".[0].command"})
			if got := strings.TrimSpace(out.String()); code != 0 || got != cmd {
				t.Errorf("%s: search %q finds %q first (exit %d), want %q", s.Name, m[1], got, code, cmd)
			}
		}
	}
	if found != len(want) {
		t.Errorf("found %d searches in the skills, want %d", found, len(want))
	}
}
