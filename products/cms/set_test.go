package cms_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/envvar"
	"github.com/reearth/cli/sdk/envvar/envvartest"
)

// setupAccount runs as the named token account "me" instead of
// REEARTH_CMS_TOKEN, with no workspace or project in the environment.
func setupAccount(t *testing.T, api *fakeServer, extra envvar.Map) {
	t.Helper()
	env := envvar.Map{"REEARTH_CMS_TOKEN": "", "REEARTH_CMS_WORKSPACE": "", "REEARTH_CMS_PROJECT": ""}
	for k, v := range extra {
		env[k] = v
	}
	setup(t, api, env)
	cfg := "version: 1\nactive: me\naccounts:\n  me:\n    env: prod\n    kind: token\n    workspace: ws-account\n    insecure_storage: true\n"
	if err := os.MkdirAll("config", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("config", "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("config", "credentials.json"), []byte(`{"me":{"kind":"token","token":"account-token"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

// setupAccountKeep changes the environment like setupAccount but keeps the
// config written so far, by running in the same directory.
func setupAccountKeep(t *testing.T, api *fakeServer, extra envvar.Map) {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	env := envvar.Map{
		"REEARTH_CONFIG_DIR":   filepath.Join(dir, "config"),
		"REEARTH_CACHE_DIR":    filepath.Join(dir, "cache"),
		"REEARTH_DATA_DIR":     filepath.Join(dir, "data"),
		"REEARTH_CMS_BASE_URL": api.srv.URL,
	}
	for k, v := range extra {
		env[k] = v
	}
	envvartest.Fake(t, env)
}

func TestSetSavesWorkspaceAndProject(t *testing.T) {
	models := reply(map[string]any{"models": []any{}})
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/{ws}/projects/{p}/models": models,
	})
	setupAccount(t, api, nil)

	// Without a project, model list fails; the workspace is the account's.
	if r := run(t, "cms", "set"); r.code != 0 || r.out != "workspace\tws-account\taccount me\nproject\t\t\n" {
		t.Fatalf("nothing saved: %+v", r)
	}
	if r := run(t, "cms", "model", "list"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "cms set project") {
		t.Fatalf("no project: %+v", r)
	}

	if r := run(t, "cms", "set", "workspace", "ws-saved"); r.code != 0 {
		t.Fatalf("set workspace: %+v", r)
	}
	if r := run(t, "cms", "set", "project", "proj-saved"); r.code != 0 {
		t.Fatalf("set project: %+v", r)
	}
	if r := run(t, "cms", "set"); r.code != 0 || r.out != "workspace\tws-saved\taccount me\nproject\tproj-saved\taccount me\n" {
		t.Fatalf("show: %+v", r)
	}
	if r := run(t, "cms", "model", "list"); r.code != 0 {
		t.Fatalf("model list: %+v", r)
	}
	// Flags still come first.
	if r := run(t, "cms", "model", "list", "-w", "ws-flag", "-p", "proj-flag"); r.code != 0 {
		t.Fatalf("flags: %+v", r)
	}
	got := api.requests()
	if len(got) != 2 || got[0].Path != "/api/ws-saved/projects/proj-saved/models" || got[1].Path != "/api/ws-flag/projects/proj-flag/models" {
		t.Fatalf("requests: %+v", got)
	}
	if got[0].Auth != "Bearer account-token" {
		t.Fatalf("auth: %q", got[0].Auth)
	}

	// The workspace falls back to the account's once the saved one is removed.
	if r := run(t, "cms", "unset", "workspace"); r.code != 0 {
		t.Fatalf("unset: %+v", r)
	}
	if r := run(t, "cms", "set", "--json"); r.code != 0 || !strings.Contains(r.out, `"value": "ws-account"`) {
		t.Fatalf("after unset: %+v", r)
	}
}

func TestSetIsIgnoredWithAToken(t *testing.T) {
	api := newFakeServer(t, nil)
	// REEARTH_CMS_TOKEN authenticates instead of the account, so nothing
	// saved on the account is used: neither its workspace nor the project.
	setupAccount(t, api, envvar.Map{"REEARTH_CMS_TOKEN": "test-token"})
	r := run(t, "cms", "set", "project", "proj-saved")
	if r.code != 0 || !strings.Contains(r.errOut, "REEARTH_CMS_TOKEN is set, so values saved on the account are not used") {
		t.Fatalf("set: %+v", r)
	}
	// set shows what commands use: neither the saved project nor the account's workspace.
	if r := run(t, "cms", "set"); r.code != 0 || r.out != "workspace\t\t\nproject\t\t\n" {
		t.Fatalf("show: %+v", r)
	}
	r = run(t, "cms", "model", "list", "-w", "ws1")
	if r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "project") {
		t.Fatalf("project with a token: %+v", r)
	}
	r = run(t, "cms", "model", "list", "-p", "proj")
	if r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "workspace") {
		t.Fatalf("workspace with a token: %+v", r)
	}
	if got := api.requests(); len(got) != 0 {
		t.Fatalf("requests: %+v", got)
	}
}

func TestSavedProjectGoesWithTheSavedWorkspace(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/{ws}/projects/{p}/models": reply(map[string]any{"models": []any{}}),
	})
	setupAccount(t, api, nil)
	for _, args := range [][]string{{"workspace", "ws-saved"}, {"project", "proj-saved"}} {
		if r := run(t, append([]string{"cms", "set"}, args...)...); r.code != 0 {
			t.Fatalf("set %v: %+v", args, r)
		}
	}

	// Another workspace from -w does not take the saved project with it.
	r := run(t, "cms", "model", "list", "-w", "ws-other")
	if r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "the saved project proj-saved goes with the saved workspace, and the workspace comes from --workspace") {
		t.Fatalf("-w: %+v", r)
	}
	if got := api.requests(); len(got) != 0 {
		t.Fatalf("requests: %+v", got)
	}

	// Nor does one from the environment; set shows that.
	setupAccountKeep(t, api, envvar.Map{"REEARTH_CMS_WORKSPACE": "ws-env"})
	if r := run(t, "cms", "model", "list"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "comes from REEARTH_CMS_WORKSPACE") {
		t.Fatalf("env: %+v", r)
	}
	r = run(t, "cms", "set")
	if r.code != 0 || r.out != "workspace\tws-env\tREEARTH_CMS_WORKSPACE\nproject\t\t\n" || !strings.Contains(r.errOut, "goes with the saved workspace") {
		t.Fatalf("show: %+v", r)
	}
}

func TestSetWorkspaceDropsTheProjectOfAnotherWorkspace(t *testing.T) {
	setupAccount(t, newFakeServer(t, nil), nil)
	for _, args := range [][]string{{"workspace", "ws-a"}, {"project", "proj-a"}, {"workspace", "ws-a"}} {
		if r := run(t, append([]string{"cms", "set"}, args...)...); r.code != 0 {
			t.Fatalf("set %v: %+v", args, r)
		}
	}
	// The same workspace again keeps the project.
	if r := run(t, "cms", "set"); r.out != "workspace\tws-a\taccount me\nproject\tproj-a\taccount me\n" {
		t.Fatalf("same workspace: %+v", r)
	}
	r := run(t, "cms", "set", "workspace", "ws-b")
	if r.code != 0 || !strings.Contains(r.errOut, "Unset the cms project proj-a, which was in the previous workspace") {
		t.Fatalf("set ws-b: %+v", r)
	}
	if r := run(t, "cms", "set"); r.out != "workspace\tws-b\taccount me\nproject\t\t\n" {
		t.Fatalf("after: %+v", r)
	}
}

// Unsetting the workspace falls back to the account's, so a project saved
// with another workspace goes too; one saved with the account's stays.
func TestUnsetWorkspaceDropsTheProjectOfAnotherWorkspace(t *testing.T) {
	setupAccount(t, newFakeServer(t, nil), nil)
	for _, args := range [][]string{{"workspace", "ws-saved"}, {"project", "my-alias"}} {
		if r := run(t, append([]string{"cms", "set"}, args...)...); r.code != 0 {
			t.Fatalf("set %v: %+v", args, r)
		}
	}
	r := run(t, "cms", "unset", "workspace")
	if r.code != 0 || !strings.Contains(r.errOut, "Unset the cms project my-alias, which was in the previous workspace") {
		t.Fatalf("unset: %+v", r)
	}
	if r := run(t, "cms", "set"); r.out != "workspace\tws-account\taccount me\nproject\t\t\n" {
		t.Fatalf("after: %+v", r)
	}

	for _, args := range [][]string{{"workspace", "ws-account"}, {"project", "my-alias"}} {
		if r := run(t, append([]string{"cms", "set"}, args...)...); r.code != 0 {
			t.Fatalf("set %v: %+v", args, r)
		}
	}
	if r := run(t, "cms", "unset", "workspace"); r.code != 0 || strings.Contains(r.errOut, "my-alias") {
		t.Fatalf("unset the account's: %+v", r)
	}
	if r := run(t, "cms", "set"); r.out != "workspace\tws-account\taccount me\nproject\tmy-alias\taccount me\n" {
		t.Fatalf("kept: %+v", r)
	}
}

func TestATokenHintDoesNotSuggestSet(t *testing.T) {
	setupAccount(t, newFakeServer(t, nil), envvar.Map{"REEARTH_CMS_TOKEN": "test-token"})
	r := run(t, "cms", "model", "list", "-w", "ws1")
	if r.code != cmdutil.ExitUsage || strings.Contains(r.errOut, "save one") ||
		!strings.Contains(r.errOut, "pass -p (REEARTH_CMS_TOKEN is set, so values saved on the account are not used)") {
		t.Fatalf("%+v", r)
	}
	// Without a token, the hint suggests set.
	setupAccount(t, newFakeServer(t, nil), nil)
	if r := run(t, "cms", "model", "list", "-w", "ws1"); !strings.Contains(r.errOut, "save one with `reearth cms set project <id>`") {
		t.Fatalf("no token: %+v", r)
	}
}
