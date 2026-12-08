package cms_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/envvar"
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
	if r := run(t, "cms", "set", "project", "proj-saved"); r.code != 0 {
		t.Fatalf("set: %+v", r)
	}
	r := run(t, "cms", "model", "list", "-w", "ws1")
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
