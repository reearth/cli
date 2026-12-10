package cms_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/reearth/cli/sdk/cmdutil"
)

func TestModelCreate(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"POST /api/ws1/projects/proj/models": reply(map[string]any{
			"id": "m1", "key": "parks", "name": "Parks", "projectId": "p1", "schemaId": "s1",
		}),
	})
	setup(t, api, nil)

	for _, args := range [][]string{{"--name", "Parks"}, {"--key", "parks"}} {
		if r := run(t, append([]string{"cms", "model", "create"}, args...)...); r.code != cmdutil.ExitUsage {
			t.Errorf("%v: %+v", args, r)
		}
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests without --name or --key", n)
	}

	r := run(t, "cms", "model", "create", "--name", "Parks", "--key", "parks", "--description", "City parks", "--json=id,key,schemaId")
	if r.code != 0 || !strings.Contains(r.out, `"schemaId": "s1"`) || !strings.Contains(r.errOut, "Created model m1") {
		t.Fatalf("create: %+v", r)
	}
	if b := api.requests()[0].Body; b["name"] != "Parks" || b["key"] != "parks" || b["description"] != "City parks" {
		t.Fatalf("body: %+v", b)
	}
}

func TestCreateShowsTheServerError(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"POST /api/ws1/projects/proj/models": func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"error":"key is already used"}`, http.StatusBadRequest)
		},
	})
	setup(t, api, nil)
	r := run(t, "cms", "model", "create", "--name", "Parks", "--key", "parks")
	if r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "key is already used") {
		t.Fatalf("%+v", r)
	}
}

func TestProjectCreateErrors(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"POST /api/ws1/projects": func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"error":"alias is already used"}`, http.StatusBadRequest)
		},
	})
	setup(t, api, nil)
	r := run(t, "cms", "project", "create", "--name", "x", "--alias", "taken")
	if r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "alias is already used") || strings.Contains(r.errOut, "model's schema") {
		t.Fatalf("taken alias: %+v", r)
	}

	// No workspace: nothing is sent.
	setup(t, api, map[string]string{"REEARTH_CMS_WORKSPACE": ""})
	if r := run(t, "cms", "project", "create", "--name", "x"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "workspace") {
		t.Fatalf("no workspace: %+v", r)
	}
	if n := len(api.requests()); n != 1 {
		t.Fatalf("made %d requests, want 1", n)
	}
}

func TestProjectCreateReadsAnyCreatedResponse(t *testing.T) {
	// A 200 without a Content-Type still means the project was created.
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"POST /api/ws1/projects": func(w http.ResponseWriter, _ *http.Request) {
			w.Header()["Content-Type"] = nil
			_, _ = w.Write([]byte(`{"id":"p1","alias":"a","name":"x","workspaceId":"ws1"}`))
		},
	})
	setup(t, api, nil)
	if r := run(t, "cms", "project", "create", "--name", "x", "--json=id"); r.code != 0 || !strings.Contains(r.out, `"id": "p1"`) {
		t.Fatalf("%+v", r)
	}
}

func TestModelCreateNeedsAProject(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"POST /api/ws1/projects/proj/models": reply(map[string]any{"id": "m1", "key": "parks"}),
	})
	setup(t, api, map[string]string{"REEARTH_CMS_PROJECT": ""})
	if r := run(t, "cms", "model", "create", "--name", "Parks", "--key", "parks"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "project") {
		t.Fatalf("no project: %+v", r)
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests without a project", n)
	}
	// An empty --description is left out.
	setup(t, api, nil)
	if r := run(t, "cms", "model", "create", "--name", "Parks", "--key", "parks"); r.code != 0 {
		t.Fatalf("create: %+v", r)
	}
	if b := api.requests()[0].Body; b["description"] != nil {
		t.Fatalf("sent an empty description: %+v", b)
	}
}
