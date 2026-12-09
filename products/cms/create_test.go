package cms_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/reearth/cli/sdk/cmdutil"
)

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
