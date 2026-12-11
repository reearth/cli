package cms_test

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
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

func TestModelCopy(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"POST /api/ws1/projects/proj/models/parks/copy": reply(map[string]any{"id": "m2", "key": "parks-copy", "name": "Parks (copy)"}),
	})
	setup(t, api, nil)
	if r := run(t, "cms", "model", "copy", "parks", "--name", "x"); r.code != cmdutil.ExitUsage {
		t.Fatalf("without --key: %+v", r)
	}
	r := run(t, "cms", "model", "copy", "parks", "--name", "Parks (copy)", "--key", "parks-copy", "--json=id,key")
	if r.code != 0 || !strings.Contains(r.out, `"id": "m2"`) || !strings.Contains(r.errOut, "Copied model parks to m2") {
		t.Fatalf("copy: %+v", r)
	}
	if b := api.requests()[0].Body; b["name"] != "Parks (copy)" || b["key"] != "parks-copy" {
		t.Fatalf("body: %+v", b)
	}
}

func TestModelImport(t *testing.T) {
	var form map[string]string
	result := map[string]any{"modelId": "m1", "itemsCount": 2, "insertedCount": 2, "updatedCount": 0, "ignoredCount": 0,
		"newFields": []any{map[string]any{"id": "f9", "key": "area", "name": "area", "type": "number"}}}
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"PUT /api/ws1/projects/proj/models/parks/import": func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
				if err := r.ParseMultipartForm(1 << 20); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				form = map[string]string{}
				for k, v := range r.MultipartForm.Value {
					form[k] = v[0]
				}
				fh, hdr, err := r.FormFile("file")
				if err == nil {
					b, _ := io.ReadAll(fh)
					form["file"] = hdr.Filename + ":" + string(b)
				}
			}
			writeJSON(w, result)
		},
	})
	setup(t, api, nil)
	file := filepath.Join(t.TempDir(), "parks.json")
	if err := os.WriteFile(file, []byte(`[{"title":"A"}]`), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"parks", "--format", "json", "--strategy", "insert"},
		{"parks", "-f", file, "--asset", "a1", "--format", "json", "--strategy", "insert"},
		{"parks", "-f", file, "--strategy", "insert"},
		{"parks", "-f", file, "--format", "csv", "--strategy", "insert"},
		{"parks", "-f", file, "--format", "json", "--strategy", "replace"},
		{"parks", "-f", file, "--format", "json", "--strategy", "upsert"}, // needs --yes
	} {
		if r := run(t, append([]string{"cms", "model", "import"}, args...)...); r.code != cmdutil.ExitUsage {
			t.Errorf("%v: %+v", args, r)
		}
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests with bad flags", n)
	}

	r := run(t, "cms", "model", "import", "parks", "-f", file, "--format", "geojson", "--strategy", "insert", "--geometry-field", "location", "--json=insertedCount")
	if r.code != 0 || !strings.Contains(r.out, `"insertedCount": 2`) {
		t.Fatalf("file: %+v", r)
	}
	if form["format"] != "geoJson" || form["strategy"] != "insert" || form["mutateSchema"] != "false" ||
		form["geometryFieldKey"] != "location" || form["file"] != `parks.json:[{"title":"A"}]` {
		t.Fatalf("form: %+v", form)
	}

	r = run(t, "cms", "model", "import", "parks", "--asset", "a1", "--format", "json", "--strategy", "upsert", "--mutate-schema", "--yes")
	if r.code != 0 {
		t.Fatalf("asset: %+v", r)
	}
	reqs := api.requests()
	if b := reqs[len(reqs)-1].Body; b["assetId"] != "a1" || b["format"] != "json" || b["strategy"] != "upsert" || b["mutateSchema"] != true {
		t.Fatalf("body: %+v", b)
	}

	r = runTTY(t, "cms", "model", "import", "parks", "--asset", "a1", "--format", "json", "--strategy", "insert")
	if r.code != 0 || !strings.Contains(r.out, "inserted") || !strings.Contains(r.out, "area (number)") {
		t.Fatalf("human: %+v", r)
	}
}

func TestCommentListUpdateDelete(t *testing.T) {
	comment := map[string]any{"id": "c1", "authorType": "integration", "content": "Checked", "createdAt": "2026-01-01T00:00:00Z"}
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/models/parks/items/it1/comments":       reply(map[string]any{"comments": []any{comment}}),
		"GET /api/ws1/projects/proj/assets/a1/comments":                    reply(map[string]any{}),
		"PATCH /api/ws1/projects/proj/models/parks/items/it1/comments/c1":  reply(comment),
		"PATCH /api/ws1/projects/proj/assets/a1/comments/c1":               reply(comment),
		"DELETE /api/ws1/projects/proj/models/parks/items/it1/comments/c1": reply(map[string]any{"id": "c1"}),
		"DELETE /api/ws1/projects/proj/assets/a1/comments/c1":              reply(map[string]any{"id": "c1"}),
	})
	setup(t, api, nil)

	for _, args := range [][]string{
		{"list", "item", "it1"},                // no -m
		{"list", "asset", "a1", "-m", "parks"}, // -m on an asset
		{"list", "model", "m1"},
		{"list", "", "a1"},
		{"update", "asset", "a1", "c1", "-c", "", "--yes"},
		{"delete", "asset", "a1", "c1", "--yes"}, // --yes is not enough
	} {
		if r := run(t, append([]string{"cms", "comment"}, args...)...); r.code != cmdutil.ExitUsage {
			t.Errorf("%v: %+v", args, r)
		}
	}
	if r := run(t, "cms", "comment", "update", "asset", "a1", "c1", "--yes"); r.code == 0 {
		t.Fatalf("without -c: %+v", r)
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests with bad arguments", n)
	}

	if r := run(t, "cms", "comment", "list", "item", "it1", "-m", "parks", "--json=id,content"); r.code != 0 || !strings.Contains(r.out, `"content": "Checked"`) {
		t.Fatalf("list item: %+v", r)
	}
	if r := run(t, "cms", "comment", "list", "asset", "a1", "--json=id"); r.code != 0 || strings.TrimSpace(r.out) != "[]" {
		t.Fatalf("list asset: %+v", r)
	}
	if r := runTTY(t, "cms", "comment", "list", "item", "it1", "-m", "parks"); r.code != 0 || !strings.Contains(r.out, "integration") {
		t.Fatalf("list human: %+v", r)
	}
	if r := run(t, "cms", "comment", "update", "item", "it1", "c1", "-m", "parks", "-c", "Again", "--yes"); r.code != 0 {
		t.Fatalf("update item: %+v", r)
	}
	if r := run(t, "cms", "comment", "edit", "asset", "a1", "c1", "-c", "Fine", "--yes"); r.code != 0 {
		t.Fatalf("edit asset: %+v", r)
	}
	if b := changes(api); b[0].Body["content"] != "Again" || b[1].Body["content"] != "Fine" {
		t.Fatalf("bodies: %+v", b)
	}
	if r := run(t, "cms", "comment", "delete", "item", "it1", "c1", "-m", "parks", "--confirm", "c1"); r.code != 0 || !strings.Contains(r.errOut, "Deleted comment c1") {
		t.Fatalf("delete item: %+v", r)
	}
	if r := runInput(t, "c1\n", "cms", "comment", "delete", "asset", "a1", "c1"); r.code != 0 {
		t.Fatalf("delete asset: %+v", r)
	}
}

func TestNewCommandsRefusedInSafeMode(t *testing.T) {
	api := newFakeServer(t, nil)
	setup(t, api, envvar.Map{"REEARTH_CMS_SAFE_MODE": "true"})
	for _, args := range [][]string{
		{"asset", "delete", "a1", "--confirm", "a1"},
		{"model", "import", "parks", "--asset", "a1", "--format", "json", "--strategy", "update", "--yes"},
		{"model", "import", "parks", "--asset", "a1", "--format", "json", "--strategy", "upsert", "--yes"},
		{"comment", "update", "asset", "a1", "c1", "-c", "x", "--yes"},
		{"comment", "delete", "asset", "a1", "c1", "--confirm", "c1"},
	} {
		if r := run(t, append([]string{"cms"}, args...)...); r.code == 0 || !strings.Contains(r.errOut, "safe mode") {
			t.Errorf("%v: %+v", args, r)
		}
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests in safe mode", n)
	}
}

// An import that fails with a 5xx is not sent again: the server may have
// imported already, and a second insert would add the items twice.
func TestModelImportIsNotRetried(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"PUT /api/ws1/projects/proj/models/parks/import": status(http.StatusBadGateway),
	})
	setup(t, api, nil)
	file := filepath.Join(t.TempDir(), "parks.json")
	if err := os.WriteFile(file, []byte(`[]`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, src := range [][]string{{"--asset", "a1"}, {"-f", file}} {
		before := len(api.requests())
		r := run(t, append([]string{"cms", "model", "import", "parks", "--format", "json", "--strategy", "insert"}, src...)...)
		if r.code == 0 {
			t.Fatalf("%v: %+v", src, r)
		}
		if n := len(api.requests()) - before; n != 1 {
			t.Fatalf("%v: sent %d times", src, n)
		}
		if !strings.Contains(r.errOut, "may have gone through") {
			t.Fatalf("%v: no hint that the import may have run: %+v", src, r)
		}
	}
}

// A wrong -f fails as a usage error before the confirm prompt and sends nothing.
func TestModelImportBadFile(t *testing.T) {
	api := newFakeServer(t, nil)
	setup(t, api, nil)
	dir := t.TempDir()
	for _, file := range []string{filepath.Join(dir, "missing.json"), dir} {
		r := run(t, "cms", "model", "import", "parks", "-f", file, "--format", "json", "--strategy", "upsert")
		if r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "-f") {
			t.Errorf("%s: %+v", file, r)
		}
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests", n)
	}
}

// A comment over several lines stays on one row of the table.
func TestCommentListMultiline(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/assets/a1/comments": reply(map[string]any{"comments": []any{
			map[string]any{"id": "c1", "content": "first line\nsecond line"}}}),
	})
	setup(t, api, nil)
	r := run(t, "cms", "comment", "list", "asset", "a1")
	if r.code != 0 || !strings.Contains(r.out, "first line second line") || strings.Count(strings.TrimSpace(r.out), "\n") != 0 {
		t.Fatalf("%+v", r)
	}
}

// Safe mode refuses only imports that change existing items.
func TestModelImportInsertInSafeMode(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"PUT /api/ws1/projects/proj/models/parks/import": reply(map[string]any{"modelId": "m1", "insertedCount": 1}),
	})
	setup(t, api, envvar.Map{"REEARTH_CMS_SAFE_MODE": "true"})
	if r := run(t, "cms", "model", "import", "parks", "--asset", "a1", "--format", "json", "--strategy", "insert"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
}
