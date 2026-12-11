package cms_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/reearth/cli/sdk/app"
	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/envvar"
	"github.com/reearth/cli/sdk/iostreams"
)

var projectJSON = map[string]any{
	"id": "p1", "alias": "city-parks", "name": "City parks", "description": "", "workspaceId": "ws1",
	"license": "", "readme": "", "accessibility": map[string]any{"visibility": "PRIVATE"},
	"createdAt": "2026-12-01T00:00:00Z", "updatedAt": "2026-12-01T00:00:00Z",
}

func TestProjectGet(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/city-parks": reply(projectJSON),
		"GET /api/ws1/projects/proj":       reply(projectJSON),
	})
	setup(t, api, nil)
	if r := run(t, "cms", "project", "get", "city-parks", "--json=id,alias"); r.code != 0 || !strings.Contains(r.out, `"alias": "city-parks"`) {
		t.Fatalf("by argument: %+v", r)
	}
	// Without an argument, the project comes from -p and its defaults.
	if r := run(t, "cms", "project", "get"); r.code != 0 {
		t.Fatalf("from the default: %+v", r)
	}
	reqs := api.requests()
	if reqs[len(reqs)-1].Path != "/api/ws1/projects/proj" {
		t.Fatalf("requests: %+v", reqs)
	}
}

func TestProjectUpdate(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"PATCH /api/ws1/projects/city-parks": reply(projectJSON),
	})
	setup(t, api, nil)

	if r := run(t, "cms", "project", "update", "city-parks", "--yes"); r.code != cmdutil.ExitUsage {
		t.Fatalf("no flags: %+v", r)
	}
	if r := run(t, "cms", "project", "update", "city-parks", "--name", "", "--yes"); r.code != cmdutil.ExitUsage {
		t.Fatalf("empty name: %+v", r)
	}
	if r := run(t, "cms", "project", "update", "city-parks", "--name", "x"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "--yes") {
		t.Fatalf("without --yes: %+v", r)
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests", n)
	}

	r := run(t, "cms", "project", "update", "city-parks", "--name", "City parks", "--description", "", "--yes")
	if r.code != 0 || !strings.Contains(r.errOut, "Updated project p1") {
		t.Fatalf("update: %+v", r)
	}
	b := api.requests()[0].Body
	if b["name"] != "City parks" || b["description"] != "" {
		t.Fatalf("body: %+v", b)
	}
	if _, ok := b["alias"]; ok {
		t.Fatalf("sent an alias that was not passed: %+v", b)
	}
}

func TestProjectDelete(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"DELETE /api/ws1/projects/city-parks": reply(map[string]any{"id": "p1"}),
		"DELETE /api/ws1/projects/gone":       status(http.StatusNotFound),
	})
	setup(t, api, nil)

	// The project is never taken from -p or its defaults.
	if r := run(t, "cms", "project", "delete", "--yes"); r.code != cmdutil.ExitUsage {
		t.Fatalf("no argument: %+v", r)
	}
	if r := run(t, "cms", "project", "delete", "city-parks"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "--confirm city-parks") {
		t.Fatalf("without --yes: %+v", r)
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests", n)
	}
	r := run(t, "cms", "project", "delete", "city-parks", "--confirm", "city-parks", "--json")
	if r.code != 0 || !strings.Contains(r.out, `"id": "p1"`) || !strings.Contains(r.out, `"deleted": true`) {
		t.Fatalf("delete: %+v", r)
	}
	if r := run(t, "cms", "project", "delete", "gone", "--confirm", "gone"); r.code != cmdutil.ExitNotFound {
		t.Fatalf("not found: %+v", r)
	}
}

func TestModelUpdate(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"PATCH /api/ws1/projects/proj/models/parks": reply(map[string]any{
			"id": "m1", "key": "city-parks", "name": "Parks", "projectId": "p1", "schemaId": "s1",
		}),
	})
	setup(t, api, nil)

	for _, args := range [][]string{{"--yes"}, {"--key", "", "--yes"}, {"--name", "", "--yes"}} {
		if r := run(t, append([]string{"cms", "model", "update", "parks"}, args...)...); r.code != cmdutil.ExitUsage {
			t.Errorf("%v: %+v", args, r)
		}
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests", n)
	}
	r := run(t, "cms", "model", "update", "parks", "--key", "city-parks", "--yes", "--json=id,key")
	if r.code != 0 || !strings.Contains(r.out, `"key": "city-parks"`) || !strings.Contains(r.errOut, "Updated model m1") {
		t.Fatalf("update: %+v", r)
	}
	b := api.requests()[0].Body
	if b["key"] != "city-parks" || len(b) != 1 {
		t.Fatalf("body: %+v", b)
	}
}

func TestModelDelete(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"DELETE /api/ws1/projects/proj/models/parks": reply(map[string]any{"id": "m1"}),
	})
	setup(t, api, nil)
	if r := run(t, "cms", "model", "delete", "parks"); r.code != cmdutil.ExitUsage {
		t.Fatalf("without --yes: %+v", r)
	}
	r := run(t, "cms", "model", "delete", "parks", "--confirm", "parks", "--json")
	if r.code != 0 || !strings.Contains(r.out, `"id": "m1"`) {
		t.Fatalf("delete: %+v", r)
	}
}

func TestUpdateAndDeleteRefusedInSafeMode(t *testing.T) {
	api := newFakeServer(t, nil)
	setup(t, api, envvar.Map{"REEARTH_CMS_SAFE_MODE": "true"})
	for _, args := range [][]string{
		{"project", "update", "city-parks", "--name", "x"},
		{"project", "delete", "city-parks"},
		{"model", "update", "parks", "--name", "x"},
		{"model", "delete", "parks"},
	} {
		r := run(t, append(append([]string{"cms"}, args...), "--yes")...)
		if r.code == 0 || !strings.Contains(r.errOut, "safe mode") {
			t.Errorf("%v: %+v", args, r)
		}
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests in safe mode", n)
	}
}

func TestUpdateAndDeleteEdgeCases(t *testing.T) {
	renamed := map[string]any{}
	for k, v := range projectJSON {
		renamed[k] = v
	}
	renamed["alias"] = "parks-2026"
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"PATCH /api/ws1/projects/proj":       reply(projectJSON),
		"PATCH /api/ws1/projects/city-parks": reply(renamed),
		"PATCH /api/ws1/projects/taken": func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"error":"alias is already used"}`, http.StatusBadRequest)
		},
		"PATCH /api/ws1/projects/proj/models/parks": reply(map[string]any{"id": "m1", "key": "parks", "name": "Parks"}),
		"PATCH /api/ws1/projects/proj/models/gone":  status(http.StatusNotFound),
		"DELETE /api/ws1/projects/proj/models/gone": status(http.StatusNotFound),
	})
	setup(t, api, nil)

	// Without an argument, update takes the project from its defaults.
	if r := run(t, "cms", "project", "update", "--name", "x", "--yes"); r.code != 0 {
		t.Fatalf("from the default: %+v", r)
	}
	// The prompt names where the change goes.
	if r := run(t, "cms", "model", "delete", "parks"); !strings.Contains(r.errOut, "in project proj") {
		t.Fatalf("prompt: %+v", r)
	}
	if r := run(t, "cms", "project", "delete", "city-parks"); !strings.Contains(r.errOut, "in workspace ws1") {
		t.Fatalf("prompt: %+v", r)
	}
	// A changed alias tells what to update.
	if r := run(t, "cms", "project", "update", "city-parks", "--alias", "parks-2026", "--yes"); r.code != 0 || !strings.Contains(r.errOut, "old alias city-parks") {
		t.Fatalf("alias change: %+v", r)
	}
	if r := run(t, "cms", "project", "update", "taken", "--alias", "x", "--yes"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "alias is already used") {
		t.Fatalf("server refusal: %+v", r)
	}
	for _, args := range [][]string{{"project", "get", ""}, {"project", "delete", "", "--yes"}, {"model", "delete", "", "--yes"}, {"model", "update", "", "--name", "x", "--yes"}} {
		if r := run(t, append([]string{"cms"}, args...)...); r.code != cmdutil.ExitUsage {
			t.Errorf("empty argument %v: %+v", args, r)
		}
	}
	n := len(api.requests())
	if r := run(t, "cms", "model", "update", "parks", "--description", "", "--yes"); r.code != 0 {
		t.Fatalf("clear description: %+v", r)
	}
	if b := api.requests()[n].Body; b["description"] != "" || len(b) != 1 {
		t.Fatalf("body: %+v", b)
	}
	if r := run(t, "cms", "model", "update", "gone", "--name", "x", "--yes"); r.code != cmdutil.ExitNotFound {
		t.Fatalf("update not found: %+v", r)
	}
	if r := run(t, "cms", "model", "delete", "gone", "--confirm", "gone"); r.code != cmdutil.ExitNotFound {
		t.Fatalf("delete not found: %+v", r)
	}
}

func TestViewAndEditAliases(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"GET /api/ws1/projects/city-parks":                    reply(projectJSON),
		"PATCH /api/ws1/projects/city-parks":                  reply(projectJSON),
		"PATCH /api/ws1/projects/proj/models/parks":           reply(map[string]any{"id": "m1", "key": "parks"}),
		"GET /api/ws1/projects/proj/models/parks":             reply(map[string]any{"id": "m1", "key": "parks"}),
		"GET /api/ws1/projects/proj/models/parks/items/it1":   reply(item),
		"PATCH /api/ws1/projects/proj/models/parks/items/it1": reply(item),
		"GET /api/ws1/projects/proj/assets/a1":                reply(map[string]any{"id": "a1"}),
	})
	setup(t, api, nil)
	for _, args := range [][]string{
		{"project", "view", "city-parks"},
		{"project", "edit", "city-parks", "--name", "x", "--yes"},
		{"model", "edit", "parks", "--name", "x", "--yes"},
		{"model", "view", "parks"},
		{"item", "view", "it1", "-m", "parks"},
		{"item", "edit", "it1", "-m", "parks", "-k", "title", "-t", "text", "-v", "x", "--yes"},
		{"asset", "view", "a1"},
	} {
		if r := run(t, append([]string{"cms"}, args...)...); r.code != 0 {
			t.Errorf("%v: %+v", args, r)
		}
	}
}

// runInput runs on a terminal, as a person types input.
func runInput(t *testing.T, input string, args ...string) result {
	t.Helper()
	ios, in, out, errOut := iostreams.Test()
	ios.SetTTY(true, true, true)
	in.WriteString(input)
	f := app.NewFactory(opts, ios)
	code := app.Execute(f, opts, args)
	return result{out.String(), errOut.String(), code}
}

func TestDeleteNeedsTheName(t *testing.T) {
	api := newFakeServer(t, map[string]http.HandlerFunc{
		"DELETE /api/ws1/projects/city-parks":        reply(map[string]any{"id": "p1"}),
		"DELETE /api/ws1/projects/proj/models/parks": reply(map[string]any{"id": "m1"}),
	})
	setup(t, api, nil)

	// --yes alone does not delete, and the hint names the flag to pass.
	for _, args := range [][]string{{"project", "delete", "city-parks", "--yes"}, {"model", "delete", "parks", "--yes"}} {
		r := run(t, append([]string{"cms"}, args...)...)
		if r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "--confirm "+args[2]) {
			t.Errorf("%v: %+v", args, r)
		}
	}
	if r := run(t, "cms", "project", "delete", "city-parks", "--confirm", "city-park"); r.code != cmdutil.ExitUsage || !strings.Contains(r.errOut, "does not match") {
		t.Fatalf("mismatch: %+v", r)
	}
	// On a terminal the name is typed, even with --yes; anything else cancels.
	if r := runInput(t, "y\n", "cms", "project", "delete", "city-parks", "--yes"); r.code != cmdutil.ExitCancel {
		t.Fatalf("typed y: %+v", r)
	}
	if n := len(api.requests()); n != 0 {
		t.Fatalf("made %d requests without the name", n)
	}
	r := runInput(t, "city-parks\n", "cms", "project", "delete", "city-parks")
	if r.code != 0 || !strings.Contains(r.errOut, "cannot be undone") || !strings.Contains(r.errOut, "Type city-parks to confirm") {
		t.Fatalf("typed the name: %+v", r)
	}
	if r := runInput(t, "parks\n", "cms", "model", "delete", "parks"); r.code != 0 {
		t.Fatalf("model: %+v", r)
	}
	if n := len(api.requests()); n != 2 {
		t.Fatalf("made %d requests, want 2", n)
	}
}
