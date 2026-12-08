package visualizer

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/envvar"
)

// setupAccounts replaces the REEARTH_TOKEN account of setup with two named
// token accounts, "me" (active) and "other", both sending test-token.
func setupAccounts(t *testing.T, api *fakeAPI, extra envvar.Map) {
	t.Helper()
	env := envvar.Map{"REEARTH_TOKEN": ""}
	for k, v := range extra {
		env[k] = v
	}
	setup(t, api, env)
	cfg := "version: 1\nactive: me\naccounts:\n" +
		"  me:\n    env: prod\n    kind: token\n    insecure_storage: true\n" +
		"  other:\n    env: prod\n    kind: token\n    insecure_storage: true\n"
	if err := os.MkdirAll("config", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("config", "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	creds := `{"me":{"kind":"token","token":"test-token"},"other":{"kind":"token","token":"test-token"}}`
	if err := os.WriteFile(filepath.Join("config", "credentials.json"), []byte(creds), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSetSavesDefaultsOnTheAccount(t *testing.T) {
	list := func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{"items": []any{}, "totalCount": 0})
	}
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"GET /workspaces/ws-saved/projects": list,
		"GET /projects/my-project": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, 200, projectJSON("01hqp100000000000000000000", "Parks"))
		},
	})
	setupAccounts(t, api, nil)

	r := run(t, "vis", "set")
	if r.code != 0 || r.out != "workspace\t\t\nproject\t\t\n" {
		t.Fatalf("nothing set: %+v", r)
	}
	if r := run(t, "vis", "project", "list"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "vis set workspace") {
		t.Fatalf("no workspace: %+v", r)
	}

	if r := run(t, "vis", "set", "workspace", "ws-saved"); r.code != 0 || !strings.Contains(r.errOut, "for account me") {
		t.Fatalf("set workspace: %+v", r)
	}
	if r := run(t, "vis", "set", "project", "my-project", "--json"); r.code != 0 ||
		!strings.Contains(r.out, `"account": "me"`) || !strings.Contains(r.out, `"value": "my-project"`) {
		t.Fatalf("set project: %+v", r)
	}
	b, err := os.ReadFile(filepath.Join("config", "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); !strings.Contains(s, "defaults:\n      visualizer:\n        project: my-project\n        workspace: ws-saved\n") {
		t.Fatalf("config:\n%s", s)
	}

	r = run(t, "vis", "set")
	if r.code != 0 || r.out != "workspace\tws-saved\taccount me\nproject\tmy-project\taccount me\n" {
		t.Fatalf("show: %+v", r)
	}
	if r := run(t, "vis", "project", "list"); r.code != 0 {
		t.Fatalf("list: %+v", r)
	}
	// The saved project and workspace are used together: the alias needs the workspace.
	if r := run(t, "vis", "project", "view", "--json=id"); r.code != 0 {
		t.Fatalf("view: %+v", r)
	}
	reqs := api.reqs()
	if got := reqs[len(reqs)-1]; got.Path != "/projects/my-project" || got.Query != "workspace=ws-saved" {
		t.Fatalf("view request: %+v", got)
	}

	// Another account has its own defaults.
	if r := run(t, "vis", "set", "--account", "other"); r.code != 0 || r.out != "workspace\t\t\nproject\t\t\n" {
		t.Fatalf("other account: %+v", r)
	}

	if r := run(t, "vis", "unset", "project"); r.code != 0 || !strings.Contains(r.errOut, "Unset") {
		t.Fatalf("unset: %+v", r)
	}
	if r := run(t, "vis", "unset", "project"); r.code != 0 || !strings.Contains(r.errOut, "No visualizer project was set") {
		t.Fatalf("unset again: %+v", r)
	}
	if r := run(t, "vis", "project", "view"); r.code != cmdutil.ExitUsage {
		t.Fatalf("view after unset: %+v", r)
	}
}

func TestSetComesAfterTheEnvironmentAndProjectFile(t *testing.T) {
	setupAccounts(t, nil, envvar.Map{"REEARTH_VISUALIZER_WORKSPACE": "ws-env"})
	r := run(t, "vis", "set", "workspace", "ws-saved")
	if r.code != 0 || !strings.Contains(r.errOut, "REEARTH_VISUALIZER_WORKSPACE sets the workspace to ws-env") {
		t.Fatalf("env: %+v", r)
	}
	if r := run(t, "vis", "set"); r.code != 0 || !strings.HasPrefix(r.out, "workspace\tws-env\tREEARTH_VISUALIZER_WORKSPACE\n") {
		t.Fatalf("show env: %+v", r)
	}

	setupAccounts(t, nil, nil)
	if err := os.WriteFile(".reearth.yaml", []byte("visualizer:\n  project: from-file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := run(t, "vis", "set", "project", "saved"); r.code != 0 || !strings.Contains(r.errOut, "sets the project to from-file") {
		t.Fatalf("project file: %+v", r)
	}
}

func TestSetRefusesBadInput(t *testing.T) {
	setupAccounts(t, nil, nil)
	for _, args := range [][]string{
		{"vis", "set", "workspace"},
		{"vis", "set", "color", "red"},
		{"vis", "set", "workspace", " "},
		{"vis", "unset", "color"},
	} {
		if r := run(t, args...); r.code != cmdutil.ExitUsage {
			t.Errorf("%v: %+v", args, r)
		}
	}

	// A REEARTH_TOKEN account has no config entry to save on.
	setup(t, nil, nil)
	if r := run(t, "vis", "set", "workspace", "ws"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "REEARTH_VISUALIZER_WORKSPACE") {
		t.Fatalf("token account: %+v", r)
	}
}

func TestSetIsIgnoredWithAProductToken(t *testing.T) {
	api := newFakeAPI(t, nil)
	// REEARTH_VISUALIZER_TOKEN authenticates instead of the account, so the
	// workspace and project saved on the account are not used.
	setupAccounts(t, api, envvar.Map{"REEARTH_VISUALIZER_TOKEN": "test-token"})
	r := run(t, "vis", "set", "workspace", "ws-saved")
	if r.code != 0 || !strings.Contains(r.errOut, "REEARTH_VISUALIZER_TOKEN is set, so values saved on the account are not used") {
		t.Fatalf("set: %+v", r)
	}
	if r := run(t, "vis", "set", "project", "my-project"); r.code != 0 {
		t.Fatalf("set project: %+v", r)
	}
	if r := run(t, "vis", "set"); r.code != 0 || r.out != "workspace\t\t\nproject\t\t\n" {
		t.Fatalf("show: %+v", r)
	}
	if r := run(t, "vis", "project", "list"); r.code != cmdutil.ExitUsage {
		t.Fatalf("list: %+v", r)
	}
	if r := run(t, "vis", "project", "view"); r.code != cmdutil.ExitUsage {
		t.Fatalf("view: %+v", r)
	}
	if got := api.reqs(); len(got) != 0 {
		t.Fatalf("requests: %+v", got)
	}
}

func TestSavedProjectIsNotUsedWithAnotherWorkspace(t *testing.T) {
	api := newFakeAPI(t, nil)
	setupAccounts(t, api, nil)
	for _, args := range [][]string{{"workspace", "ws-a"}, {"project", "parks"}} {
		if r := run(t, append([]string{"vis", "set"}, args...)...); r.code != 0 {
			t.Fatalf("set %v: %+v", args, r)
		}
	}
	// "parks" is an alias in ws-a; ws-b may have its own "parks".
	for _, args := range [][]string{
		{"vis", "project", "view", "-w", "ws-b"},
		{"vis", "plugin", "list", "-w", "ws-b"},
		{"vis", "story", "publish", "-w", "ws-b"},
	} {
		r := run(t, args...)
		if r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "goes with the saved workspace, and the workspace comes from --workspace") {
			t.Errorf("%v: %+v", args, r)
		}
	}
	if got := api.reqs(); len(got) != 0 {
		t.Fatalf("requests: %+v", got)
	}
}
