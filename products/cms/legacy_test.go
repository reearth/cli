package cms_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reearth/cli/products/cms"
	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/envvar"
)

func TestLegacyPath(t *testing.T) {
	for _, tt := range []struct{ method, in, want string }{
		{"GET", "ws/projects", "ws/projects"},
		{"PATCH", "ws/projects/p", "ws/projects/p"},
		{"GET", "ws/projects/p/models", "projects/p/models"},
		{"PATCH", "ws/projects/p/models/m", "projects/p/models/m"},
		{"GET", "ws/projects/p/models/m/schema.json", "projects/p/models/m/schema.json"},
		{"GET", "ws/projects/p/models/m/metadata_schema.json", "projects/p/models/m/metadata_schema.json"},
		{"PUT", "ws/projects/p/models/m/import", "models/m/import"},
		{"POST", "ws/projects/p/models/m/copy", "models/m/copy"},
		{"GET", "ws/projects/p/models/m/items", "projects/p/models/m/items"},
		{"GET", "ws/projects/p/models/m/items.csv", "projects/p/models/m/items.csv"},
		{"GET", "ws/projects/p/models/m/items.geojson", "projects/p/models/m/items.geojson"},
		{"GET", "ws/projects/p/models/m/items/i", "items/i"},
		{"POST", "ws/projects/p/models/m/items/i/publish", "items/i/publish"},
		{"GET", "ws/projects/p/models/m/items/i/comments", "items/i/comments"},
		{"DELETE", "ws/projects/p/models/m/items/i/comments/c", "items/i/comments/c"},
		{"POST", "ws/projects/p/schemata/s/fields", "schemata/s/fields"},
		{"PATCH", "ws/projects/p/schemata/s/fields/f", "schemata/s/fields/f"},
		{"GET", "ws/projects/p/assets", "projects/p/assets"},
		{"POST", "ws/projects/p/assets", "projects/p/assets"},
		{"DELETE", "ws/projects/p/assets", "assets"},
		{"POST", "ws/projects/p/assets/uploads", "projects/p/assets/uploads"},
		{"GET", "ws/projects/p/assets/a", "assets/a"},
		{"PATCH", "ws/projects/p/assets/a/comments/c", "assets/a/comments/c"},
		{"GET", "ws/projects/p/groups/g", "projects/p/groups/g"},
		// An item or asset whose ID is a route's name is still one.
		{"GET", "ws/projects/p/models/m/items/filter/comments", "items/filter/comments"},
		{"GET", "ws/projects/p/models/m/items/filter", "items/filter"},
		{"DELETE", "ws/projects/p/assets/uploads", "assets/uploads"},
		// An escaped slash stays inside its segment.
		{"GET", "ws/projects/p/models/m/items/a%2Fb", "items/a%2Fb"},
	} {
		got, err := cms.LegacyPath(tt.method, strings.Split(tt.in, "/"))
		if err != nil || strings.Join(got, "/") != tt.want {
			t.Errorf("%s %s: got %q, %v; want %q", tt.method, tt.in, strings.Join(got, "/"), err, tt.want)
		}
	}
	for _, in := range []string{
		"ws/projects/p/models/m/items/i/unpublish",
		"ws/projects/p/models/m/items/filter",
	} {
		if got, err := cms.LegacyPath("POST", strings.Split(in, "/")); err == nil {
			t.Errorf("%s: got %q, want an error", in, got)
		}
	}
}

// legacyServer answers every request with body and records it.
func legacyServer(t *testing.T, body any) *fakeServer {
	t.Helper()
	return newFakeServer(t, map[string]http.HandlerFunc{"/": reply(body)})
}

func TestLegacyModeSendsLegacyPaths(t *testing.T) {
	api := legacyServer(t, item)
	// No workspace: the commands in a project need none.
	setup(t, api, envvar.Map{"REEARTH_CMS_LEGACY": "true", "REEARTH_CMS_WORKSPACE": ""})

	for _, tt := range []struct {
		args []string
		want string
	}{
		// Through the SDK client.
		{[]string{"item", "get", "it1", "-m", "parks"}, "GET /api/items/it1"},
		{[]string{"item", "delete", "it1", "-m", "parks", "--yes"}, "DELETE /api/items/it1"},
		{[]string{"item", "create", "-m", "parks", "-k", "title", "-t", "text", "-v", "x"}, "POST /api/projects/proj/models/parks/items"},
		{[]string{"model", "get", "parks"}, "GET /api/projects/proj/models/parks"},
		{[]string{"comment", "asset", "a1", "-c", "Fine"}, "POST /api/assets/a1/comments"},
		// Through the generated client.
		{[]string{"item", "list", "-m", "parks"}, "GET /api/projects/proj/models/parks/items"},
		{[]string{"item", "publish", "it1", "-m", "parks", "--yes"}, "POST /api/items/it1/publish"},
		{[]string{"asset", "list"}, "GET /api/projects/proj/assets"},
		{[]string{"model", "copy", "m1", "--name", "x", "--key", "y"}, "POST /api/models/m1/copy"},
	} {
		before := len(api.requests())
		r := run(t, append([]string{"cms"}, tt.args...)...)
		got := api.requests()[before:]
		if len(got) != 1 || got[0].Method+" "+got[0].Path != tt.want {
			t.Errorf("%v: requests %+v, want %s (%+v)", tt.args, got, tt.want, r)
			continue
		}
		if got[0].Auth != "Bearer test-token" {
			t.Errorf("%v: auth %q", tt.args, got[0].Auth)
		}
	}

	if r := run(t, "cms", "item", "get", "it1", "-m", "parks", "--json=id"); r.code != 0 || !strings.Contains(r.out, `"id": "it1"`) {
		t.Fatalf("item get: %+v", r)
	}
}

// A workspace that is given, as people who also use a current server have,
// is left out of the paths in a project. Fields are under the schema.
func TestLegacyModeDropsAGivenWorkspace(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/projects/proj/models/parks": reply(map[string]any{"id": "m1", "key": "parks", "schemaId": "s1"}),
		"POST /api/schemata/s1/fields": reply(map[string]any{
			"id": "f1", "key": "title", "name": "title", "type": "text", "required": false, "multiple": false,
		}),
	})
	setup(t, api, envvar.Map{"REEARTH_CMS_LEGACY": "true"})
	if r := run(t, "cms", "field", "create", "parks", "-w", "other", "--key", "title", "--type", "text"); r.code != 0 {
		t.Fatalf("field create: %+v", r)
	}
	got := api.requests()
	if len(got) != 2 || got[0].Path != "/api/projects/proj/models/parks" || got[1].Path != "/api/schemata/s1/fields" {
		t.Fatalf("requests: %+v", got)
	}
}

// The project routes were under the workspace before the others were.
func TestLegacyModeKeepsTheWorkspaceForProjects(t *testing.T) {
	api := legacyServer(t, map[string]any{"id": "p1", "alias": "proj", "name": "Proj"})
	setup(t, api, envvar.Map{"REEARTH_CMS_LEGACY": "true"})
	if r := run(t, "cms", "project", "get", "proj"); r.code != 0 {
		t.Fatalf("project get: %+v", r)
	}
	if got := api.requests(); len(got) != 1 || got[0].Path != "/api/ws1/projects/proj" {
		t.Fatalf("requests: %+v", got)
	}

	setup(t, api, envvar.Map{"REEARTH_CMS_LEGACY": "true", "REEARTH_CMS_WORKSPACE": ""})
	if r := run(t, "cms", "project", "get", "proj"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "a workspace is required") {
		t.Fatalf("without a workspace: %+v", r)
	}
}

func TestLegacyModeRefusesUnpublish(t *testing.T) {
	api := legacyServer(t, item)
	setup(t, api, envvar.Map{"REEARTH_CMS_LEGACY": "1"})
	r := run(t, "cms", "item", "unpublish", "it1", "-m", "parks", "--yes")
	if r.code != cmdutil.ExitError || !strings.Contains(r.errOut, "not available in legacy mode") {
		t.Fatalf("unpublish: %+v", r)
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests", n)
	}
}

func TestLegacyModeKeepsSafeMode(t *testing.T) {
	api := legacyServer(t, item)
	setup(t, api, envvar.Map{"REEARTH_CMS_LEGACY": "true", "REEARTH_CMS_SAFE_MODE": "true"})
	if r := run(t, "cms", "item", "delete", "it1", "-m", "parks", "--yes"); r.code == 0 || !strings.Contains(r.errOut, "safe mode") {
		t.Fatalf("delete: %+v", r)
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests", n)
	}
}

func TestLegacyModeInvalidValue(t *testing.T) {
	api := legacyServer(t, item)
	setup(t, api, envvar.Map{"REEARTH_CMS_LEGACY": "maybe"})
	r := run(t, "cms", "item", "get", "it1", "-m", "parks")
	if r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "legacy mode must be true or false") || !strings.Contains(r.errOut, "REEARTH_CMS_LEGACY") {
		t.Fatalf("invalid: %+v", r)
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests", n)
	}
}

// A base URL with a path keeps it, and an escaped ID stays escaped.
func TestLegacyModeUnderABasePath(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.EscapedPath())
		writeJSON(w, item)
	}))
	t.Cleanup(srv.Close)
	api := legacyServer(t, item)
	setup(t, api, envvar.Map{"REEARTH_CMS_LEGACY": "true", "REEARTH_CMS_BASE_URL": srv.URL + "/cms/"})
	if r := run(t, "cms", "item", "get", "a b", "-m", "parks"); r.code != 0 {
		t.Fatalf("item get: %+v", r)
	}
	if len(got) != 1 || got[0] != "/cms/api/items/a%20b" {
		t.Fatalf("paths: %q", got)
	}
}

// A web app answers any path with its page. That is reported as a wrong base
// URL, by both API clients, and not as JSON that cannot be read.
func TestHTMLAnswerNamesTheBaseURL(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"/": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<!doctype html><html></html>"))
		},
		"/api/ws1/projects/proj/models/gone": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusNotFound)
		},
	})
	for _, env := range []envvar.Map{nil, {"REEARTH_CMS_LEGACY": "true"}} {
		setup(t, api, env)
		for _, args := range [][]string{
			{"model", "list"}, // the SDK client
			{"asset", "list"}, // the generated client
			{"item", "get", "it1", "-m", "parks"},
		} {
			r := run(t, append([]string{"cms"}, args...)...)
			if r.code != cmdutil.ExitError || !strings.Contains(r.errOut, api.srv.URL+" answered with an HTML page") || !strings.Contains(r.errOut, "REEARTH_CMS_BASE_URL") {
				t.Errorf("%v %v: %+v", env, args, r)
			}
			if strings.Contains(r.errOut, "invalid character") {
				t.Errorf("%v %v: the JSON error shows: %s", env, args, r.errOut)
			}
		}
	}
	// An HTML error page is still its status.
	setup(t, api, nil)
	if r := run(t, "cms", "model", "get", "gone"); r.code != cmdutil.ExitNotFound {
		t.Fatalf("not found: %+v", r)
	}
}
