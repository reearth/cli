package cms_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/reearth/cli/sdk/cmdutil"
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

	for _, args := range [][]string{{"parks", "--key", "title"}, {"parks", "--type", "text"}, {"parks", "--key", "x", "--type", "txt"}, {"", "--key", "x", "--type", "text"}, {"parks", "--key", "x", "--type", "reference"}, {"parks", "--key", "x", "--type", "group"}, {"parks", "--key", "x", "--type", "richText"}} {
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
