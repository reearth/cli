package cms_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/envvar"
)

func TestFieldCreate(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/models/parks": reply(map[string]any{
			"id": "m1", "key": "parks", "schemaId": "s1", "metadataSchemaId": "ms1",
		}),
		"POST /api/ws1/projects/proj/schemata/s1/fields": reply(map[string]any{
			"id": "f1", "key": "title", "name": "title", "type": "text", "required": true, "multiple": false,
		}),
		"POST /api/ws1/projects/proj/schemata/ms1/fields": reply(map[string]any{
			"id": "f2", "key": "note", "name": "note", "type": "textArea", "required": false, "multiple": false,
		}),
	})
	setup(t, api, nil)

	for _, args := range [][]string{{"parks", "--key", "title"}, {"parks", "--type", "text"}, {"parks", "--key", "x", "--type", "txt"}, {"", "--key", "x", "--type", "text"}, {"parks", "--key", "x", "--type", "reference"}, {"parks", "--key", "x", "--type", "group"}, {"parks", "--key", "x", "--type", "richText"}, {"parks", "--key", "x", "--type", "checkbox"}, {"parks", "--key", "x", "--type", "tag"}} {
		if r := run(t, append([]string{"cms", "field", "create"}, args...)...); r.code != cmdutil.ExitUsage {
			t.Errorf("%v: %+v", args, r)
		}
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests with bad flags", n)
	}

	r := run(t, "cms", "field", "create", "parks", "--key", "title", "--type", "text", "--required", "--json=id,key,type")
	if r.code != 0 || !strings.Contains(r.out, `"type": "text"`) || !strings.Contains(r.errOut, "Added field title") {
		t.Fatalf("create: %+v", r)
	}
	reqs := api.requests()
	if b := reqs[len(reqs)-1].Body; b["key"] != "title" || b["type"] != "text" || b["required"] != true || b["multiple"] != false {
		t.Fatalf("body: %+v", b)
	}

	if r := run(t, "cms", "field", "create", "parks", "--key", "note", "--type", "textArea", "--metadata"); r.code != 0 || !strings.Contains(r.errOut, "Added field note") {
		t.Fatalf("metadata: %+v", r)
	}
	reqs = api.requests()
	if last := reqs[len(reqs)-1]; last.Path != "/api/ws1/projects/proj/schemata/ms1/fields" || last.Body["required"] != false || last.Body["multiple"] != false {
		t.Fatalf("metadata request: %+v", last)
	}
}

// The type is shown as the server returns it: a date field comes back as
// datetime.
func TestFieldCreateShowsTheServerType(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/models/parks": reply(map[string]any{"id": "m1", "key": "parks", "schemaId": "s1"}),
		"POST /api/ws1/projects/proj/schemata/s1/fields": reply(map[string]any{
			"id": "f1", "key": "opened", "name": "opened", "type": "datetime", "required": false, "multiple": false,
		}),
	})
	setup(t, api, nil)
	r := run(t, "cms", "field", "create", "parks", "--key", "opened", "--type", "date", "--json=type")
	if r.code != 0 || !strings.Contains(r.out, `"type": "datetime"`) {
		t.Fatalf("%+v", r)
	}
	if b := api.requests()[1].Body; b["type"] != "date" {
		t.Fatalf("body: %+v", b)
	}
}

func TestFieldCreateRefused(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/models/parks": reply(map[string]any{"id": "m1", "key": "parks", "schemaId": "s1"}),
		"POST /api/ws1/projects/proj/schemata/s1/fields": func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"error":"key is already used"}`, http.StatusBadRequest)
		},
	})
	setup(t, api, nil)
	r := run(t, "cms", "field", "create", "parks", "--key", "title", "--type", "text")
	if r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "key is already used") {
		t.Fatalf("%+v", r)
	}
}

func TestFieldCreateWithoutMetadataSchema(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/models/parks": reply(map[string]any{"id": "m1", "key": "parks", "schemaId": "s1"}),
	})
	setup(t, api, nil)
	r := run(t, "cms", "field", "create", "parks", "--key", "note", "--type", "text", "--metadata")
	if r.code != cmdutil.ExitError || !strings.Contains(r.errOut, "no metadata schema") {
		t.Fatalf("%+v", r)
	}
	if reqs := api.requests(); len(reqs) != 1 || reqs[0].Method != http.MethodGet {
		t.Fatalf("requests: %+v", reqs)
	}
}

func TestFieldCreateUnknownModel(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/models/nope": status(http.StatusNotFound),
	})
	setup(t, api, nil)
	if r := run(t, "cms", "field", "create", "nope", "--key", "x", "--type", "text"); r.code != cmdutil.ExitNotFound {
		t.Fatalf("%+v", r)
	}
}

func fieldServer(t *testing.T) *fakeServer {
	return newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/models/parks": reply(map[string]any{
			"id": "m1", "key": "parks", "schemaId": "s1", "metadataSchemaId": "ms1",
		}),
		"PATCH /api/ws1/projects/proj/schemata/s1/fields/f1": reply(map[string]any{
			"id": "f1", "key": "name", "name": "title", "type": "text", "required": false, "multiple": false,
		}),
		"PATCH /api/ws1/projects/proj/schemata/s1/fields/title": reply(map[string]any{
			"id": "f1", "key": "name", "name": "title", "type": "text", "required": false, "multiple": false,
		}),
		"PATCH /api/ws1/projects/proj/schemata/ms1/fields/note": reply(map[string]any{
			"id": "f2", "key": "note", "name": "note", "type": "text", "required": true, "multiple": false,
		}),
		"PATCH /api/ws1/projects/proj/schemata/s1/fields/gone":   status(http.StatusNotFound),
		"DELETE /api/ws1/projects/proj/schemata/s1/fields/title": reply(map[string]any{"id": "f1"}),
		"DELETE /api/ws1/projects/proj/schemata/ms1/fields/note": reply(map[string]any{"id": "f2"}),
		"DELETE /api/ws1/projects/proj/schemata/s1/fields/gone":  status(http.StatusNotFound),
	})
}

// changes returns the requests that change something: all but the GETs
// that look up a model's schema.
func changes(api *fakeServer) []request {
	var out []request
	for _, r := range api.requests() {
		if r.Method != http.MethodGet {
			out = append(out, r)
		}
	}
	return out
}

func TestFieldUpdate(t *testing.T) {
	api := fieldServer(t)
	setup(t, api, nil)

	for _, args := range [][]string{
		{"parks", "title", "--yes"},
		{"parks", "title", "--key", "", "--yes"},
		{"parks", "title", "--type", "textArea", "--yes"}, // no --type on update
		{"parks", "", "--key", "x", "--yes"},
		{"parks", "title", "--key", "x"}, // no --yes off a terminal
	} {
		if r := run(t, append([]string{"cms", "field", "update"}, args...)...); r.code != cmdutil.ExitUsage {
			t.Errorf("%v: %+v", args, r)
		}
	}
	// Declining on a terminal changes nothing either.
	if r := runInput(t, "n\n", "cms", "field", "update", "parks", "title", "--required"); r.code != cmdutil.ExitCancel {
		t.Fatalf("declined: %+v", r)
	}
	if n := len(changes(api)); n != 0 {
		t.Fatalf("made %d changes", n)
	}

	r := run(t, "cms", "field", "update", "parks", "title", "--key", "name", "--required=false", "--yes", "--json=id,key")
	if r.code != 0 || !strings.Contains(r.out, `"key": "name"`) || !strings.Contains(r.errOut, "old key title") {
		t.Fatalf("update: %+v", r)
	}
	b := changes(api)[0].Body
	if b["key"] != "name" || b["required"] != false || len(b) != 2 {
		t.Fatalf("body: %+v", b)
	}
	// Given by ID, the field is still found after its key changes: no hint.
	if r := run(t, "cms", "field", "update", "parks", "f1", "--key", "name", "--yes"); r.code != 0 || strings.Contains(r.errOut, "old key") {
		t.Fatalf("by ID: %+v", r)
	}
	if r := runInput(t, "y\n", "cms", "field", "edit", "parks", "note", "--required", "--metadata"); r.code != 0 {
		t.Fatalf("metadata on a terminal: %+v", r)
	}
	if last := changes(api)[len(changes(api))-1]; last.Path != "/api/ws1/projects/proj/schemata/ms1/fields/note" {
		t.Fatalf("metadata request: %+v", last)
	}
	if r := run(t, "cms", "field", "update", "parks", "gone", "--required", "--yes"); r.code != cmdutil.ExitNotFound || !strings.Contains(r.errOut, "pass --metadata") {
		t.Fatalf("not found: %+v", r)
	}
}

func TestFieldDelete(t *testing.T) {
	api := fieldServer(t)
	setup(t, api, nil)

	if r := run(t, "cms", "field", "delete", "parks", "title", "--yes"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "--confirm title") {
		t.Fatalf("--yes alone: %+v", r)
	}
	if r := run(t, "cms", "field", "delete", "parks", "title", "--confirm", "titl"); r.code != cmdutil.ExitUsage {
		t.Fatalf("mismatch: %+v", r)
	}
	if r := runInput(t, "y\n", "cms", "field", "delete", "parks", "title"); r.code != cmdutil.ExitCancel {
		t.Fatalf("typed y: %+v", r)
	}
	if n := len(changes(api)); n != 0 {
		t.Fatalf("made %d changes", n)
	}

	r := runInput(t, "title\n", "cms", "field", "delete", "parks", "title")
	if r.code != 0 || !strings.Contains(r.errOut, "from model parks in project proj") || !strings.Contains(r.errOut, "Deleted field f1") {
		t.Fatalf("delete: %+v", r)
	}
	if r := run(t, "cms", "field", "delete", "parks", "note", "--metadata", "--confirm", "note", "--json"); r.code != 0 || !strings.Contains(r.out, `"id": "f2"`) {
		t.Fatalf("metadata: %+v", r)
	}
	if r := run(t, "cms", "field", "delete", "parks", "gone", "--confirm", "gone"); r.code != cmdutil.ExitNotFound || !strings.Contains(r.errOut, "pass --metadata") {
		t.Fatalf("not found: %+v", r)
	}
}

// On a model without metadata fields, a metadata field is not found, and
// nothing is asked or changed.
func TestFieldUpdateAndDeleteWithoutMetadataSchema(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/models/parks": reply(map[string]any{"id": "m1", "key": "parks", "schemaId": "s1"}),
	})
	setup(t, api, nil)
	for _, args := range [][]string{
		{"update", "parks", "note", "--required", "--metadata", "--yes"},
		{"delete", "parks", "note", "--metadata", "--confirm", "note"},
	} {
		r := run(t, append([]string{"cms", "field"}, args...)...)
		if r.code != cmdutil.ExitNotFound || !strings.Contains(r.errOut, "has no metadata fields") {
			t.Errorf("%v: %+v", args, r)
		}
	}
	if n := len(changes(api)); n != 0 {
		t.Fatalf("made %d changes", n)
	}
}

func TestFieldUpdateAndDeleteRefusedInSafeMode(t *testing.T) {
	api := fieldServer(t)
	setup(t, api, envvar.Map{"REEARTH_CMS_SAFE_MODE": "true"})
	for _, args := range [][]string{
		{"update", "parks", "title", "--required", "--yes"},
		{"delete", "parks", "title", "--confirm", "title"},
	} {
		if r := run(t, append([]string{"cms", "field"}, args...)...); r.code == 0 || !strings.Contains(r.errOut, "safe mode") {
			t.Errorf("%v: %+v", args, r)
		}
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests in safe mode", n)
	}
}

func TestFieldCreateWarnsOfDeprecatedTypes(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/models/parks": reply(map[string]any{"id": "m1", "key": "parks", "schemaId": "s1"}),
		"POST /api/ws1/projects/proj/schemata/s1/fields": reply(map[string]any{
			"id": "f1", "key": "area", "name": "area", "type": "geometryObject", "required": false, "multiple": false,
		}),
	})
	setup(t, api, nil)
	r := run(t, "cms", "field", "create", "parks", "--key", "area", "--type", "geometryObject")
	if r.code != 0 || !strings.Contains(r.errOut, "deprecated in the CMS") {
		t.Fatalf("%+v", r)
	}
}

// checkbox is for metadata fields only.
func TestFieldCreateCheckboxNeedsMetadata(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/proj/models/parks": reply(map[string]any{"id": "m1", "key": "parks", "schemaId": "s1", "metadataSchemaId": "ms1"}),
		"POST /api/ws1/projects/proj/schemata/ms1/fields": reply(map[string]any{
			"id": "f1", "key": "done", "name": "done", "type": "checkbox", "required": false, "multiple": false,
		}),
	})
	setup(t, api, nil)
	if r := run(t, "cms", "field", "create", "parks", "--key", "done", "--type", "checkbox"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "pass --metadata") {
		t.Fatalf("without --metadata: %+v", r)
	}
	if r := run(t, "cms", "field", "create", "parks", "--key", "tags", "--type", "tag", "--metadata"); r.code != cmdutil.ExitUsage {
		t.Fatalf("tag: %+v", r)
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests", n)
	}
	if r := run(t, "cms", "field", "create", "parks", "--key", "done", "--type", "checkbox", "--metadata"); r.code != 0 {
		t.Fatalf("with --metadata: %+v", r)
	}
}
