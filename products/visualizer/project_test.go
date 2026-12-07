package visualizer_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/envvar"
	"github.com/reearth/cli/sdk/envvar/envvartest"
)

type apiRequest struct {
	Method, Path, Query string
}

type fakeAPI struct {
	srv      *httptest.Server
	mu       sync.Mutex
	requests []apiRequest
}

func newFakeAPI(t *testing.T, handlers map[string]http.HandlerFunc) *fakeAPI {
	t.Helper()
	api := &fakeAPI{}
	mux := http.NewServeMux()
	for pattern, h := range handlers {
		mux.HandleFunc(pattern, h)
	}
	api.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("%s %s: Authorization = %q", r.Method, r.URL.Path, got)
		}
		if r.Header.Get("X-Reearth-Debug-User") != "" {
			t.Errorf("%s %s: sent X-Reearth-Debug-User", r.Method, r.URL.Path)
		}
		api.mu.Lock()
		api.requests = append(api.requests, apiRequest{r.Method, r.URL.Path, r.URL.RawQuery})
		api.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(api.srv.Close)
	return api
}

func (a *fakeAPI) reqs() []apiRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]apiRequest(nil), a.requests...)
}

func setupAPI(t *testing.T, api *fakeAPI, extra envvar.Map) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	env := envvar.Map{
		"REEARTH_CONFIG_DIR":          filepath.Join(dir, "config"),
		"REEARTH_CACHE_DIR":           filepath.Join(dir, "cache"),
		"REEARTH_DATA_DIR":            filepath.Join(dir, "data"),
		"REEARTH_TOKEN":               "test-token",
		"REEARTH_VISUALIZER_BASE_URL": api.srv.URL,
	}
	for k, v := range extra {
		env[k] = v
	}
	envvartest.Fake(t, env)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func apiError(status int, code, message string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": message}})
	}
}

func projectJSON(id, name string) map[string]any {
	return map[string]any{
		"id": id, "name": name, "workspaceId": "ws1", "sceneId": "sc1",
		"publishmentStatus": "private", "visibility": "private",
		"createdAt": "2026-10-01T00:00:00Z", "updatedAt": "2026-10-01T00:00:00Z",
	}
}

func TestProjectListWorkspaceResolution(t *testing.T) {
	list := func(w http.ResponseWriter, _ *http.Request) {
		pr := projectJSON("01hqp100000000000000000000", "Parks")
		pr["alias"] = "city-parks"
		writeJSON(w, 200, map[string]any{"items": []any{pr}, "totalCount": 1})
	}
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"GET /workspaces/ws-env/projects":  list,
		"GET /workspaces/ws-flag/projects": list,
		"GET /workspaces/ws-file/projects": list,
	})

	setupAPI(t, api, envvar.Map{"REEARTH_VISUALIZER_WORKSPACE": "ws-env"})
	r := run(t, "vis", "project", "list")
	if r.code != 0 || !strings.HasPrefix(r.out, "01hqp100000000000000000000\tcity-parks\tParks\tprivate\t") {
		t.Fatalf("env workspace: %+v", r)
	}
	if r := run(t, "vis", "project", "list", "-w", "ws-flag"); r.code != 0 {
		t.Fatalf("flag workspace: %+v", r)
	}
	got := api.reqs()
	if got[0].Path != "/workspaces/ws-env/projects" || got[1].Path != "/workspaces/ws-flag/projects" {
		t.Fatalf("paths: %+v", got)
	}
	if got[0].Query != "limit=20" {
		t.Fatalf("query: %q", got[0].Query)
	}

	setupAPI(t, api, nil)
	if err := os.WriteFile(".reearth.yaml", []byte("visualizer:\n  workspace: ws-file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := run(t, "vis", "project", "list"); r.code != 0 {
		t.Fatalf("file workspace: %+v", r)
	}
	if p := api.reqs()[2].Path; p != "/workspaces/ws-file/projects" {
		t.Fatalf("file workspace path: %s", p)
	}

	setupAPI(t, api, nil)
	if r := run(t, "vis", "project", "list"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "--workspace") {
		t.Fatalf("no workspace: %+v", r)
	}
	if n := len(api.reqs()); n != 3 {
		t.Fatalf("made %d requests, want 3", n)
	}
}

func TestProjectListAllFollowsCursor(t *testing.T) {
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"GET /workspaces/ws1/projects": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("cursor") == "" {
				writeJSON(w, 200, map[string]any{"items": []any{projectJSON("01hqp100000000000000000000", "A")}, "totalCount": 2, "nextCursor": "c1"})
				return
			}
			writeJSON(w, 200, map[string]any{"items": []any{projectJSON("p2", "B")}, "totalCount": 2})
		},
	})
	setupAPI(t, api, envvar.Map{"REEARTH_VISUALIZER_WORKSPACE": "ws1"})
	r := run(t, "vis", "project", "list", "--all", "--jq", "[.[].id]")
	if r.code != 0 || strings.TrimSpace(r.out) != `["01hqp100000000000000000000","p2"]` {
		t.Fatalf("%+v", r)
	}
	if q := api.reqs()[1].Query; !strings.Contains(q, "cursor=c1") {
		t.Fatalf("second page query: %q", q)
	}
}

func TestProjectListRejectsFilterCombinations(t *testing.T) {
	api := newFakeAPI(t, nil)
	setupAPI(t, api, envvar.Map{"REEARTH_VISUALIZER_WORKSPACE": "ws1"})
	for _, args := range [][]string{
		{"--starred", "--deleted"},
		{"--starred", "--keyword", "park"},
		{"--deleted", "--sort", "name"},
		{"--limit", "0"},
	} {
		r := run(t, append([]string{"vis", "project", "list"}, args...)...)
		if r.code != cmdutil.ExitUsage {
			t.Errorf("%v: exit %d, want %d (%s)", args, r.code, cmdutil.ExitUsage, r.errOut)
		}
	}
	if n := len(api.reqs()); n != 0 {
		t.Fatalf("made %d requests, want 0", n)
	}
}

func TestProjectListAPIErrorsMapToExitCodes(t *testing.T) {
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"GET /workspaces/missing/projects": apiError(404, "not_found", "workspace not found"),
		"GET /workspaces/bad/projects":     apiError(400, "invalid_input", `invalid workspace ID "bad"`),
		"GET /workspaces/expired/projects": apiError(401, "unauthorized", "unauthorized"),
		"GET /workspaces/broken/projects":  func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
	})
	setupAPI(t, api, nil)

	for ws, want := range map[string]int{
		"missing": cmdutil.ExitNotFound,
		"bad":     cmdutil.ExitUsage,
		"expired": cmdutil.ExitAuth,
		"broken":  cmdutil.ExitError,
	} {
		if r := run(t, "vis", "project", "list", "-w", ws); r.code != want {
			t.Errorf("%s: exit %d, want %d (%s)", ws, r.code, want, r.errOut)
		}
	}

	r := run(t, "vis", "project", "list", "-w", "missing", "--json")
	var e struct {
		Error struct{ Code, Message string }
	}
	if err := json.Unmarshal([]byte(r.errOut), &e); err != nil || e.Error.Code != "visualizer.not_found" || e.Error.Message != "workspace not found" {
		t.Fatalf("json error: %q", r.errOut)
	}
}

// People reading a terminal see what each status means; piped output and
// --json keep the API's value, so scripts see the same word.
func TestProjectPublishStatusLabel(t *testing.T) {
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"GET /workspaces/ws1/projects": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, 200, map[string]any{"items": []any{projectJSON("01hqp100000000000000000000", "Parks")}, "totalCount": 1})
		},
		"GET /projects/01hqp100000000000000000000": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, 200, projectJSON("01hqp100000000000000000000", "Parks"))
		},
	})
	setupAPI(t, api, envvar.Map{"REEARTH_VISUALIZER_WORKSPACE": "ws1"})

	if r := runTTY(t, "\n", "vis", "project", "view", "01hqp100000000000000000000"); r.code != 0 || !strings.Contains(r.out, "private (unpublished)") {
		t.Fatalf("view terminal: %+v", r)
	}
	if r := run(t, "vis", "project", "view", "01hqp100000000000000000000"); r.code != 0 || strings.Contains(r.out, "unpublished") || !strings.Contains(r.out, "private") {
		t.Fatalf("view piped: %+v", r)
	}
	if r := runTTY(t, "\n", "vis", "project", "list"); r.code != 0 || !strings.Contains(r.out, "private (unpublished)") {
		t.Fatalf("terminal: %+v", r)
	}
	if r := run(t, "vis", "project", "list"); r.code != 0 || strings.Contains(r.out, "unpublished") {
		t.Fatalf("piped: %+v", r)
	}
	if r := run(t, "vis", "project", "list", "--json"); r.code != 0 || !strings.Contains(r.out, `"publishmentStatus":"private"`) && !strings.Contains(r.out, `"publishmentStatus": "private"`) {
		t.Fatalf("json: %+v", r)
	}
}

func TestProjectCommandsSendWorkspace(t *testing.T) {
	api := newFakeAPI(t, map[string]http.HandlerFunc{
		"GET /projects/city-parks": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, 200, projectJSON("01hqp100000000000000000000", "Parks"))
		},
		"GET /projects/01hqzzzzzzzzzzzzzzzzzzzzzz": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, 200, projectJSON("01hqzzzzzzzzzzzzzzzzzzzzzz", "Parks"))
		},
		"DELETE /projects/city-parks":      func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) },
		"GET /projects/city-parks/plugins": func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]any{"items": []any{}}) },
	})

	setupAPI(t, api, nil)
	for _, args := range [][]string{
		{"vis", "project", "view", "city-parks", "-w", "my-team"},
		{"vis", "project", "view", "01hqzzzzzzzzzzzzzzzzzzzzzz"},
		{"vis", "project", "delete", "city-parks", "-w", "my-team", "--permanent", "--yes"},
		{"vis", "plugin", "list", "-p", "city-parks", "-w", "my-team"},
	} {
		if r := run(t, args...); r.code != 0 {
			t.Fatalf("%v: %+v", args, r)
		}
	}
	setupAPI(t, api, envvar.Map{"REEARTH_VISUALIZER_WORKSPACE": "ws-env"})
	if r := run(t, "vis", "project", "view", "city-parks"); r.code != 0 {
		t.Fatalf("env workspace: %+v", r)
	}

	want := []string{"workspace=my-team", "", "permanent=true&workspace=my-team", "workspace=my-team", "workspace=ws-env"}
	got := api.reqs()
	if len(got) != len(want) {
		t.Fatalf("made %d requests, want %d: %+v", len(got), len(want), got)
	}
	for i, q := range want {
		if got[i].Query != q {
			t.Errorf("request %d (%s %s): query %q, want %q", i, got[i].Method, got[i].Path, got[i].Query, q)
		}
	}
}

// A project alias is only unique within its workspace, so without one the
// command stops before any request, and before asking for confirmation.
func TestProjectAliasNeedsWorkspace(t *testing.T) {
	api := newFakeAPI(t, map[string]http.HandlerFunc{})
	setupAPI(t, api, nil)
	for _, args := range [][]string{
		{"vis", "project", "view", "city-parks"},
		{"vis", "project", "edit", "city-parks", "--name", "x"},
		{"vis", "project", "delete", "city-parks"},
		{"vis", "project", "restore", "city-parks"},
		{"vis", "project", "publish", "city-parks"},
		{"vis", "project", "unpublish", "city-parks"},
		{"vis", "project", "export", "city-parks", "-o", "-"},
		{"vis", "story", "publish", "city-parks"},
		{"vis", "story", "unpublish", "city-parks"},
		{"vis", "plugin", "list", "-p", "city-parks"},
		{"vis", "plugin", "uninstall", "some-plugin", "-p", "city-parks"},
	} {
		r := run(t, args...)
		if r.code != 2 || !strings.Contains(r.errOut, `"city-parks" is a project alias, which needs a workspace`) ||
			!strings.Contains(r.errOut, "--workspace") {
			t.Errorf("%v: %+v", args, r)
		}
	}
	if got := api.reqs(); len(got) != 0 {
		t.Fatalf("made requests: %+v", got)
	}
}
