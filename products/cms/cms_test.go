package cms_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/reearth/cli/products/cms"
	"github.com/reearth/cli/sdk/app"
	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/core"
	"github.com/reearth/cli/sdk/envvar"
	"github.com/reearth/cli/sdk/envvar/envvartest"
	"github.com/reearth/cli/sdk/iostreams"
)

var opts = app.Options{Name: "reearth", Products: []core.Product{cms.Product{}}}

type result struct {
	out, errOut string
	code        int
}

func run(t *testing.T, args ...string) result {
	t.Helper()
	ios, _, out, errOut := iostreams.Test()
	f := app.NewFactory(opts, ios)
	code := app.Execute(f, opts, args)
	return result{out.String(), errOut.String(), code}
}

// runTTY runs with stdout and stderr on a terminal, as a person sees it.
func runTTY(t *testing.T, args ...string) result {
	t.Helper()
	ios, _, out, errOut := iostreams.Test()
	ios.SetTTY(false, true, true)
	f := app.NewFactory(opts, ios)
	code := app.Execute(f, opts, args)
	return result{out.String(), errOut.String(), code}
}

type request struct {
	Method, Path, Query, Auth string
	Body                      map[string]any
}

// fakeServer records requests and serves handlers keyed by "METHOD /path".
type fakeServer struct {
	srv *httptest.Server
	mu  sync.Mutex
	got []request
}

func newFakeServer(t *testing.T, handlers map[string]http.HandlerFunc) *fakeServer {
	t.Helper()
	s := &fakeServer{}
	mux := http.NewServeMux()
	for pattern, h := range handlers {
		mux.HandleFunc(pattern, h)
	}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := request{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Auth: r.Header.Get("Authorization")}
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			_ = json.NewDecoder(r.Body).Decode(&req.Body)
		}
		s.mu.Lock()
		s.got = append(s.got, req)
		s.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *fakeServer) requests() []request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]request(nil), s.got...)
}

func setup(t *testing.T, api *fakeServer, extra envvar.Map) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	env := envvar.Map{
		"REEARTH_CONFIG_DIR":    filepath.Join(dir, "config"),
		"REEARTH_CACHE_DIR":     filepath.Join(dir, "cache"),
		"REEARTH_DATA_DIR":      filepath.Join(dir, "data"),
		"REEARTH_CMS_TOKEN":     "test-token",
		"REEARTH_CMS_BASE_URL":  api.srv.URL,
		"REEARTH_CMS_WORKSPACE": "ws1",
		"REEARTH_CMS_PROJECT":   "proj",
	}
	for k, v := range extra {
		env[k] = v
	}
	envvartest.Fake(t, env)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func reply(v any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, v) }
}

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

var item = map[string]any{
	"id": "it1", "modelId": "m1",
	"fields": []any{
		map[string]any{"key": "title", "type": "text", "value": "Hello"},
		map[string]any{"key": "spots", "type": "group", "value": []any{"g1"}},
		map[string]any{"key": "name", "type": "text", "value": "Gate", "group": "g1"},
	},
	"metadataFields": []any{
		map[string]any{"key": "status", "type": "select", "value": "draft"},
	},
}

// The SDK is given no token; the authenticated client sets the real one.
func TestModelListSendsTheTokenAndPrints(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/models": reply(map[string]any{
			"models": []any{map[string]any{"id": "m1", "key": "parks", "name": "Parks"}},
			"page":   1, "perPage": 50, "totalCount": 1,
		}),
	})
	setup(t, api, nil)

	r := run(t, "cms", "model", "list")
	if r.code != 0 || !strings.HasPrefix(r.out, "m1\tparks\tParks\tfalse\t") {
		t.Fatalf("%+v", r)
	}
	got := api.requests()[0]
	if got.Auth != "Bearer test-token" || got.Query != "page=1&perPage=50" {
		t.Fatalf("request: %+v", got)
	}

	r = run(t, "cms", "model", "list", "--jq", "[.[].key]")
	if r.code != 0 || strings.TrimSpace(r.out) != `["parks"]` {
		t.Fatalf("jq: %+v", r)
	}
}

func TestWorkspaceAndProjectComeFromFlagEnvOrFile(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/{ws}/projects/{p}/models": reply(map[string]any{"models": []any{}}),
	})
	setup(t, api, envvar.Map{"REEARTH_CMS_WORKSPACE": "", "REEARTH_CMS_PROJECT": ""})
	if r := run(t, "cms", "model", "list", "-p", "proj"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "-w") {
		t.Fatalf("no workspace: %+v", r)
	}
	if r := run(t, "cms", "model", "list", "-w", "ws1"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "-p") {
		t.Fatalf("no project: %+v", r)
	}
	if err := os.WriteFile(".reearth.yaml", []byte("cms:\n  workspace: ws-file\n  project: from-file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := run(t, "cms", "model", "list"); r.code != 0 {
		t.Fatalf("file: %+v", r)
	}
	if r := run(t, "cms", "model", "list", "-w", "ws-flag", "-p", "from-flag"); r.code != 0 {
		t.Fatalf("flag: %+v", r)
	}
	got := api.requests()
	if len(got) != 2 || got[0].Path != "/api/ws-file/projects/from-file/models" || got[1].Path != "/api/ws-flag/projects/from-flag/models" {
		t.Fatalf("requests: %+v", got)
	}
}

// Without -w, REEARTH_CMS_WORKSPACE or cms.workspace, the workspace is the
// shared workspace in .reearth.yaml, then the account's default.
func TestWorkspaceFallsBackToTheAccount(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/{ws}/projects/{p}/models": reply(map[string]any{"models": []any{}}),
	})
	// The account authenticates the requests, not REEARTH_CMS_TOKEN.
	setup(t, api, envvar.Map{"REEARTH_CMS_WORKSPACE": "", "REEARTH_CMS_TOKEN": ""})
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
	if r := run(t, "cms", "model", "list"); r.code != 0 {
		t.Fatalf("account: %+v", r)
	}
	if err := os.WriteFile(".reearth.yaml", []byte("workspace: ws-shared\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := run(t, "cms", "model", "list"); r.code != 0 {
		t.Fatalf("shared: %+v", r)
	}
	got := api.requests()
	if len(got) != 2 || got[0].Path != "/api/ws-account/projects/proj/models" || got[1].Path != "/api/ws-shared/projects/proj/models" {
		t.Fatalf("requests: %+v", got)
	}
	if got[0].Auth != "Bearer account-token" {
		t.Fatalf("auth: %q", got[0].Auth)
	}
}

// REEARTH_CMS_TOKEN may belong to another workspace than the account, so its
// requests never take the account's workspace.
func TestWorkspaceIgnoresTheAccountWithAToken(t *testing.T) {
	api := newFakeServer(t, nil)
	setup(t, api, envvar.Map{"REEARTH_CMS_WORKSPACE": ""})
	cfg := "version: 1\nactive: me\naccounts:\n  me:\n    env: prod\n    kind: token\n    workspace: ws-account\n"
	if err := os.MkdirAll("config", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("config", "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	r := run(t, "cms", "model", "list")
	if r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "workspace") {
		t.Fatalf("%+v", r)
	}
	if got := api.requests(); len(got) != 0 {
		t.Fatalf("requests: %+v", got)
	}
}

func TestModelGetByKey(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/models/parks":   reply(map[string]any{"id": "m1", "key": "parks"}),
		"GET /api/ws1/projects/proj/models/missing": status(http.StatusNotFound),
	})
	setup(t, api, nil)
	r := run(t, "cms", "model", "get", "parks", "--json=id")
	if r.code != 0 || !strings.Contains(r.out, `"id": "m1"`) {
		t.Fatalf("%+v", r)
	}
	if r := run(t, "cms", "model", "get", "missing"); r.code != cmdutil.ExitNotFound {
		t.Fatalf("missing: %+v", r)
	}
}

// People get one row per field, with the fields of a group under its key.
func TestItemGetListsFields(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{"GET /api/ws1/projects/proj/models/m1/items/it1": reply(item)})
	setup(t, api, nil)
	r := run(t, "cms", "item", "get", "it1", "-m", "m1")
	for _, want := range []string{"id\tit1\n", "title\ttext\tHello\n", "spots[0].name\ttext\tGate\n", "status\tselect\tdraft\n"} {
		if r.code != 0 || !strings.Contains(r.out, want) {
			t.Fatalf("missing %q: %+v", want, r)
		}
	}
	if q := api.requests()[0].Query; q != "asset=true" {
		t.Fatalf("query: %q", q)
	}
	// Machines get the item as the API returns it.
	r = run(t, "cms", "item", "get", "it1", "-m", "m1", "--jq", ".fields[2].group")
	if r.code != 0 || strings.TrimSpace(r.out) != "g1" {
		t.Fatalf("json: %+v", r)
	}
}

// Piped, every field is a column and no value is cut.
func TestItemListPlainHasEveryField(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/models/m1/items": reply(map[string]any{"items": []any{item}, "page": 1, "perPage": 50, "totalCount": 1}),
	})
	setup(t, api, nil)
	r := run(t, "cms", "item", "list", "-m", "m1")
	if r.code != 0 || !strings.HasPrefix(r.out, "it1\tHello\t") {
		t.Fatalf("%+v", r)
	}
	// On a terminal, the field keys are the column headers.
	r = runTTY(t, "cms", "item", "list", "-m", "m1")
	if r.code != 0 || !strings.Contains(r.out, "TITLE") || !strings.Contains(r.out, "Hello") {
		t.Fatalf("tty: %+v", r)
	}
}

func TestItemCreateSendsFields(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"POST /api/ws1/projects/proj/models/parks/items": reply(item),
	})
	setup(t, api, nil)
	r := run(t, "cms", "item", "create", "-m", "parks",
		"-k", "title", "-t", "text", "-v", "Hello", "-K", "status", "-T", "select", "-V", "draft", "--json=id")
	if r.code != 0 || !strings.Contains(r.out, `"it1"`) {
		t.Fatalf("%+v", r)
	}
	body, _ := json.Marshal(api.requests()[0].Body)
	if s := string(body); !strings.Contains(s, `"key":"title"`) || !strings.Contains(s, `"metadataFields":[{"key":"status","type":"select","value":"draft"}]`) {
		t.Fatalf("body: %s", s)
	}

	for _, args := range [][]string{
		{"-k", "title", "-t", "text"},
		{"-K", "status", "-V", "draft"},
		{},
	} {
		r := run(t, append([]string{"cms", "item", "create", "-m", "m1"}, args...)...)
		if r.code != cmdutil.ExitUsage {
			t.Errorf("%v: exit %d (%s)", args, r.code, r.errOut)
		}
	}
	if n := len(api.requests()); n != 1 {
		t.Fatalf("made %d requests, want 1", n)
	}
}

func TestItemCreateNamesInvalidFields(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"POST /api/ws1/projects/proj/models/parks/items": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			writeJSON(w, map[string]any{"error": "validation failed", "details": []any{
				map[string]any{"field": "location", "code": "INVALID_GEO_STRUCTURE", "detail": "not a GeoJSON geometry"},
				map[string]any{"field": "title[1]", "code": "UNIQUE_VIOLATION"},
			}})
		},
		"PATCH /api/ws1/projects/proj/models/parks/items/it1": func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"error":"invalid field"}`, http.StatusBadRequest)
		},
	})
	setup(t, api, nil)
	r := run(t, "cms", "item", "create", "-m", "parks", "-k", "location", "-t", "geometry", "-v", "x")
	want := "validation failed: location: INVALID_GEO_STRUCTURE (not a GeoJSON geometry); title[1]: UNIQUE_VIOLATION"
	if r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, want) {
		t.Fatalf("create: %+v", r)
	}
	// A 400 without details keeps the whole response in the message.
	r = run(t, "cms", "item", "update", "it1", "-m", "parks", "-k", "title", "-t", "text", "-v", "x", "--yes")
	if r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "invalid field") {
		t.Fatalf("update: %+v", r)
	}
}

func TestItemUnpublish(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"POST /api/ws1/projects/proj/models/parks/items/it1/unpublish":  reply(item),
		"POST /api/ws1/projects/proj/models/parks/items/gone/unpublish": status(http.StatusNotFound),
	})
	setup(t, api, nil)

	if r := run(t, "cms", "item", "unpublish", "it1", "-m", "parks"); r.code == 0 {
		t.Fatalf("unpublished without confirmation: %+v", r)
	}
	if r := run(t, "cms", "item", "unpublish", "it1", "-m", "parks", "--yes", "--json=id"); r.code != 0 || !strings.Contains(r.out, `"id": "it1"`) {
		t.Fatalf("unpublish: %+v", r)
	}
	if r := run(t, "cms", "item", "unpublish", "gone", "-m", "parks", "--yes"); r.code != cmdutil.ExitNotFound {
		t.Fatalf("not found: %+v", r)
	}
	if n := len(api.requests()); n != 2 {
		t.Fatalf("made %d requests, want 2", n)
	}

	setup(t, api, envvar.Map{"REEARTH_CMS_SAFE_MODE": "true"})
	if r := run(t, "cms", "item", "unpublish", "it1", "-m", "parks", "--yes"); r.code == 0 || !strings.Contains(r.errOut, "safe mode") {
		t.Fatalf("safe mode: %+v", r)
	}
}

func TestSafeModeRefusesUpdateAndDelete(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"PATCH /api/ws1/projects/proj/models/m1/items/it1":  reply(item),
		"DELETE /api/ws1/projects/proj/models/m1/items/it1": reply(map[string]any{"id": "it1"}),
		"GET /api/ws1/projects/proj/models/m1/items/it1":    reply(item),
	})
	update := []string{"cms", "item", "update", "it1", "-m", "m1", "-k", "title", "-t", "text", "-v", "x", "--yes"}
	del := []string{"cms", "item", "delete", "it1", "-m", "m1", "--yes"}

	for _, value := range []string{"true", "1", "YES"} {
		setup(t, api, envvar.Map{"REEARTH_CMS_SAFE_MODE": value})
		for _, args := range [][]string{update, del} {
			if r := run(t, args...); r.code != cmdutil.ExitError || !strings.Contains(r.errOut, "safe mode") {
				t.Errorf("%s %v: %+v", value, args[2], r)
			}
		}
	}
	setup(t, api, nil)
	if err := os.WriteFile(".reearth.yaml", []byte("cms:\n  safe_mode: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := run(t, del...); r.code != cmdutil.ExitError {
		t.Errorf(".reearth.yaml: %+v", r)
	}
	// An unknown value fails closed.
	setup(t, api, envvar.Map{"REEARTH_CMS_SAFE_MODE": "enabled"})
	if r := run(t, del...); r.code != cmdutil.ExitUsage {
		t.Errorf("invalid value: %+v", r)
	}
	// Reads still work in safe mode.
	setup(t, api, envvar.Map{"REEARTH_CMS_SAFE_MODE": "true"})
	if r := run(t, "cms", "item", "get", "it1", "-m", "m1"); r.code != 0 {
		t.Errorf("get: %+v", r)
	}
	if got := api.requests(); len(got) != 1 || got[0].Method != http.MethodGet {
		t.Fatalf("requests: %+v", got)
	}

	setup(t, api, envvar.Map{"REEARTH_CMS_SAFE_MODE": "false"})
	if r := run(t, del[:6]...); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "--yes") {
		t.Errorf("without --yes: %+v", r)
	}
	if r := run(t, update...); r.code != 0 {
		t.Errorf("update: %+v", r)
	}
	if r := run(t, append(del, "--json")...); r.code != 0 || !strings.Contains(r.out, `"deleted": true`) {
		t.Errorf("delete: %+v", r)
	}
}

// The API reaches an item only through its model, so -m is required.
func TestItemCommandsNeedTheModel(t *testing.T) {
	const path = "/api/ws1/projects/proj/models/parks/items/it1"
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET " + path:                reply(item),
		"PATCH " + path:              reply(item),
		"DELETE " + path:             reply(map[string]any{}),
		"POST " + path + "/comments": reply(map[string]any{}),
	})
	setup(t, api, nil)
	commands := [][]string{
		{"item", "get", "it1"},
		{"item", "update", "it1", "-k", "title", "-t", "text", "-v", "x", "--yes"},
		{"item", "delete", "it1", "--yes"},
		{"comment", "item", "it1", "-c", "Checked"},
	}
	for _, args := range commands {
		args = append([]string{"cms"}, args...)
		if r := run(t, args...); r.code == 0 || !strings.Contains(r.errOut, `"model"`) {
			t.Errorf("%v without -m: %+v", args, r)
		}
		if r := run(t, append(args, "-m", "parks")...); r.code != 0 {
			t.Errorf("%v: %+v", args, r)
		}
	}
	if n := len(api.requests()); n != len(commands) {
		t.Fatalf("made %d requests, want %d", n, len(commands))
	}
}

func TestAPIErrorsMapToExitCodes(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/assets/missing": status(http.StatusNotFound),
		"GET /api/ws1/projects/proj/assets/denied":  status(http.StatusUnauthorized),
		"GET /api/ws1/projects/proj/assets/invalid": status(http.StatusBadRequest),
		"GET /api/ws1/projects/proj/assets/broken":  status(http.StatusConflict),
	})
	setup(t, api, nil)
	for id, want := range map[string]struct {
		exit int
		code string
	}{
		"missing": {cmdutil.ExitNotFound, "not_found"},
		"denied":  {cmdutil.ExitAuth, "auth.rejected"},
		"invalid": {cmdutil.ExitUsage, "cms.invalid_input"},
		"broken":  {cmdutil.ExitError, "cms.request_failed"},
	} {
		r := run(t, "cms", "asset", "get", id, "--json")
		if r.code != want.exit || !strings.Contains(r.errOut, `"code":"`+want.code+`"`) {
			t.Errorf("%s: exit %d, want %d %s (%s)", id, r.code, want.exit, want.code, r.errOut)
		}
	}
}

// Files go to and come from the storage host without the CMS token.
func TestAssetFilesSkipTheToken(t *testing.T) {
	storage := newFakeServer(t, map[string]http.HandlerFunc{
		"PUT /upload": func(w http.ResponseWriter, r *http.Request) {
			if b, _ := io.ReadAll(r.Body); string(b) != "{}" {
				t.Errorf("uploaded %q", b)
			}
			// Signed URLs on hosts such as S3 refuse chunked bodies.
			if r.ContentLength != 2 || len(r.TransferEncoding) != 0 {
				t.Errorf("upload length %d, transfer encoding %v", r.ContentLength, r.TransferEncoding)
			}
		},
		"GET /files/a.geojson": func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "content") },
	})
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"POST /api/ws1/projects/proj/assets/uploads": reply(map[string]any{"url": storage.srv.URL + "/upload", "token": "up1", "contentType": "application/geo+json"}),
		"POST /api/ws1/projects/proj/assets":         reply(map[string]any{"id": "a1", "url": storage.srv.URL + "/files/a.geojson"}),
		"GET /api/ws1/projects/proj/assets/a1":       reply(map[string]any{"id": "a1", "url": storage.srv.URL + "/files/a.geojson"}),
	})
	setup(t, api, nil)
	if err := os.WriteFile("a.geojson", []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	if r := run(t, "cms", "asset", "create", "-f", "a.geojson", "--json=id"); r.code != 0 || !strings.Contains(r.out, `"a1"`) {
		t.Fatalf("create: %+v", r)
	}
	got := api.requests()
	if got[0].Body["name"] != "a.geojson" || got[1].Body["token"] != "up1" {
		t.Fatalf("api requests: %+v", got)
	}

	if r := run(t, "cms", "asset", "cat", "a1"); r.code != 0 || r.out != "content" {
		t.Fatalf("cat: %+v", r)
	}
	if r := run(t, "cms", "asset", "cp", "a1", "out.geojson"); r.code != 0 {
		t.Fatalf("cp: %+v", r)
	}
	if b, _ := os.ReadFile("out.geojson"); string(b) != "content" {
		t.Fatalf("copied %q", b)
	}

	for _, req := range storage.requests() {
		if req.Auth != "" {
			t.Errorf("%s %s sent Authorization %q to storage", req.Method, req.Path, req.Auth)
		}
	}
	for _, req := range api.requests() {
		if req.Auth != "Bearer test-token" {
			t.Errorf("%s %s: Authorization %q", req.Method, req.Path, req.Auth)
		}
	}

	for _, args := range [][]string{{}, {"-f", "a", "-u", "http://x"}, {"-u", "http://x", "--direct"}} {
		if r := run(t, append([]string{"cms", "asset", "create"}, args...)...); r.code != cmdutil.ExitUsage {
			t.Errorf("%v: %+v", args, r)
		}
	}
}

func TestComment(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"POST /api/ws1/projects/proj/models/parks/items/it1/comments": reply(map[string]any{}),
		"POST /api/ws1/projects/proj/assets/a1/comments":              reply(map[string]any{}),
	})
	setup(t, api, nil)
	if r := run(t, "cms", "comment", "item", "it1", "-m", "parks", "-c", "Checked"); r.code != 0 {
		t.Fatalf("item: %+v", r)
	}
	if r := run(t, "cms", "comment", "asset", "a1", "-c", "Fine"); r.code != 0 {
		t.Fatalf("asset: %+v", r)
	}
	got := api.requests()
	if got[0].Body["content"] != "Checked" || got[1].Body["content"] != "Fine" {
		t.Fatalf("requests: %+v", got)
	}
}

func TestAssetCreateFromURLAndDirect(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"POST /api/ws1/projects/proj/assets": func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
				writeJSON(w, map[string]any{"id": "from-url"})
				return
			}
			fh, hdr, err := r.FormFile("file")
			if err != nil {
				t.Errorf("multipart: %v", err)
				return
			}
			b, _ := io.ReadAll(fh)
			if hdr.Filename != "park.geojson" || string(b) != "{}" {
				t.Errorf("uploaded %s %q", hdr.Filename, b)
			}
			writeJSON(w, map[string]any{"id": "direct"})
		},
		"GET /api/ws1/projects/proj/assets/from-url": reply(map[string]any{"id": "from-url", "name": "image.png"}),
		// The asset is not readable yet: create still reports its ID.
		"GET /api/ws1/projects/proj/assets/direct": status(http.StatusNotFound),
	})
	setup(t, api, nil)
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("data", "park.geojson"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := run(t, "cms", "asset", "create", "-u", "https://example.com/image.png", "--json=id,name")
	if r.code != 0 || !strings.Contains(r.out, `"name": "image.png"`) {
		t.Fatalf("url: %+v", r)
	}
	if u := api.requests()[0].Body["url"]; u != "https://example.com/image.png" {
		t.Fatalf("url body: %v", u)
	}

	r = run(t, "cms", "asset", "create", "-f", filepath.Join("data", "park.geojson"), "--direct", "--json=id")
	if r.code != 0 || !strings.Contains(r.out, `"direct"`) {
		t.Fatalf("direct: %+v", r)
	}
}

func TestAssetFailures(t *testing.T) {
	storage := newFakeServer(t, map[string]http.HandlerFunc{
		"PUT /upload":     status(http.StatusForbidden),
		"GET /files/gone": status(http.StatusNotFound),
		"GET /files/ok":   func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "new") },
	})
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"POST /api/ws1/projects/proj/assets/uploads": reply(map[string]any{"url": storage.srv.URL + "/upload", "token": "up1"}),
		"GET /api/ws1/projects/proj/assets/gone":     reply(map[string]any{"id": "gone", "url": storage.srv.URL + "/files/gone"}),
		"GET /api/ws1/projects/proj/assets/nourl":    reply(map[string]any{"id": "nourl"}),
		"GET /api/ws1/projects/proj/assets/ok":       reply(map[string]any{"id": "ok", "url": storage.srv.URL + "/files/ok"}),
	})
	setup(t, api, nil)
	if err := os.WriteFile("a.geojson", []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		args []string
		exit int
		code string
	}{
		{[]string{"asset", "create", "-f", "a.geojson"}, cmdutil.ExitError, "cms.upload_failed"},
		{[]string{"asset", "create", "-f", "missing.geojson"}, cmdutil.ExitUsage, "cms.file_unreadable"},
		{[]string{"asset", "cat", "gone"}, cmdutil.ExitError, "cms.download_failed"},
		{[]string{"asset", "cp", "gone", "out.geojson"}, cmdutil.ExitError, "cms.download_failed"},
		{[]string{"asset", "cat", "nourl"}, cmdutil.ExitError, "cms.asset_no_url"},
	} {
		r := run(t, append(append([]string{"cms"}, c.args...), "--json")...)
		if r.code != c.exit || !strings.Contains(r.errOut, `"code":"`+c.code+`"`) {
			t.Errorf("%v: exit %d, want %d %s (%s)", c.args, r.code, c.exit, c.code, r.errOut)
		}
	}
	// A failed copy leaves no partial file behind.
	if _, err := os.Stat("out.geojson"); !os.IsNotExist(err) {
		t.Errorf("out.geojson: %v", err)
	}
	// ...and keeps a file that was already there.
	if err := os.WriteFile("keep.geojson", []byte("mine"), 0o640); err != nil {
		t.Fatal(err)
	}
	if r := run(t, "cms", "asset", "cp", "gone", "keep.geojson"); r.code != cmdutil.ExitError {
		t.Fatalf("cp over a file: %+v", r)
	}
	if b, _ := os.ReadFile("keep.geojson"); string(b) != "mine" {
		t.Errorf("keep.geojson is now %q", b)
	}
	// A successful copy over it keeps its mode.
	if r := run(t, "cms", "asset", "cp", "ok", "keep.geojson"); r.code != 0 {
		t.Fatalf("cp ok: %+v", r)
	}
	if b, _ := os.ReadFile("keep.geojson"); string(b) != "new" {
		t.Errorf("keep.geojson is %q", b)
	}
	if st, err := os.Stat("keep.geojson"); err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o640) {
		t.Errorf("keep.geojson mode: %v %v", st.Mode(), err)
	}
	if left, _ := filepath.Glob(".keep.geojson.*"); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

func TestPaging(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/models": reply(map[string]any{
			"models": []any{map[string]any{"id": "m1", "key": "parks"}},
			"page":   1, "perPage": 1, "totalCount": 3,
		}),
	})
	setup(t, api, nil)

	r := runTTY(t, "cms", "model", "list", "--per-page", "1")
	if r.code != 0 || !strings.Contains(r.errOut, "page 1 (3 models in all); pass --page 2 for the next") {
		t.Fatalf("hint: %+v", r)
	}
	// Machines get no hint.
	if r := run(t, "cms", "model", "list", "--per-page", "1"); strings.Contains(r.errOut, "--page 2") {
		t.Fatalf("plain hint: %+v", r)
	}

	for _, args := range [][]string{{"--page", "0"}, {"--per-page", "0"}} {
		if r := run(t, append([]string{"cms", "model", "list"}, args...)...); r.code != cmdutil.ExitUsage {
			t.Errorf("%v: %+v", args, r)
		}
	}
	if n := len(api.requests()); n != 2 {
		t.Fatalf("made %d requests, want 2", n)
	}
}

func TestHumanViews(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/assets/a1":              reply(map[string]any{"id": "a1", "name": "park.geojson", "url": "https://files.example.com/park.geojson"}),
		"DELETE /api/ws1/projects/proj/models/m1/items/it1": reply(map[string]any{}),
	})
	setup(t, api, nil)

	r := runTTY(t, "cms", "asset", "get", "a1")
	for _, want := range []string{"id", "a1", "park.geojson", "https://files.example.com/park.geojson"} {
		if r.code != 0 || !strings.Contains(r.out, want) {
			t.Fatalf("asset get missing %q: %+v", want, r)
		}
	}
	// Empty values are left out.
	if strings.Contains(r.out, "content type") {
		t.Fatalf("asset get shows an empty row: %q", r.out)
	}

	r = runTTY(t, "cms", "item", "delete", "it1", "-m", "m1", "--yes")
	if r.code != 0 || r.out != "" || !strings.Contains(r.errOut, "Deleted item it1") {
		t.Fatalf("delete: %+v", r)
	}
}
