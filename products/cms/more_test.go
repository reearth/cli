package cms_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/envvar"
)

func TestAssetDelete(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"DELETE /api/ws1/projects/proj/assets/a1": reply(map[string]any{"id": "a1"}),
	})
	setup(t, api, nil)
	if r := run(t, "cms", "asset", "delete", "a1", "--yes"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "--confirm a1") {
		t.Fatalf("--yes: %+v", r)
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests without the ID", n)
	}
	r := run(t, "cms", "asset", "delete", "a1", "--confirm", "a1", "--json=id,deleted")
	if r.code != 0 || !strings.Contains(r.out, `"deleted": true`) {
		t.Fatalf("delete: %+v", r)
	}
	if r := runInput(t, "a1\n", "cms", "asset", "delete", "a1"); r.code != 0 || !strings.Contains(r.errOut, "Type a1 to confirm") {
		t.Fatalf("typed: %+v", r)
	}
}

func TestItemExport(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/models/parks/items.csv": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "id,title\nit1,Hello\n")
		},
		"GET /api/ws1/projects/proj/models/parks/items.geojson": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"type":"FeatureCollection","features":[]}`)
		},
	})
	setup(t, api, nil)
	for _, args := range [][]string{{"-m", "parks"}, {"-m", "parks", "--format", "xml"}, {"-m", "parks", "--format", "csv", "--ref", "old"}} {
		if r := run(t, append([]string{"cms", "item", "export"}, args...)...); r.code != cmdutil.ExitUsage {
			t.Errorf("%v: %+v", args, r)
		}
	}
	// A required flag left out fails as cobra makes it, as for every -m.
	if r := run(t, "cms", "item", "export", "--format", "csv"); r.code == 0 {
		t.Fatalf("without -m: %+v", r)
	}
	r := run(t, "cms", "item", "export", "-m", "parks", "--format", "csv", "--ref", "public", "--page", "2")
	if r.code != 0 || r.out != "id,title\nit1,Hello\n" {
		t.Fatalf("csv: %+v", r)
	}
	reqs := api.requests()
	if q := query(t, reqs[len(reqs)-1]); q.Get("ref") != "public" || q.Get("page") != "2" || q.Get("perPage") != "50" {
		t.Fatalf("query: %v", q)
	}
	if r := run(t, "cms", "item", "export", "-m", "parks", "--format", "geojson"); r.code != 0 || !strings.Contains(r.out, "FeatureCollection") {
		t.Fatalf("geojson: %+v", r)
	}
}

func TestNewCommandsRefusedInSafeMode(t *testing.T) {
	api := newFakeServer(t, nil)
	setup(t, api, envvar.Map{"REEARTH_CMS_SAFE_MODE": "true"})
	for _, args := range [][]string{
		{"asset", "delete", "a1", "--confirm", "a1"},
	} {
		if r := run(t, append([]string{"cms"}, args...)...); r.code == 0 || !strings.Contains(r.errOut, "safe mode") {
			t.Errorf("%v: %+v", args, r)
		}
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests in safe mode", n)
	}
}
