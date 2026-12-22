package cms

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/core"
)

// Legacy mode is for CMS servers from before the integration API moved under
// the workspace. Both API clients build the workspace-scoped paths; in legacy
// mode legacyTransport rewrites each one to the path such a server routes, so
// the commands themselves stay the same.

// legacyWorkspace stands in for the workspace in a path that legacy mode
// rewrites to one without it, when no workspace is given.
const legacyWorkspace = "-"

// legacyMode reports whether legacy mode is on.
func legacyMode(f *core.Factory) (bool, error) {
	return boolSetting(f, "legacy", "legacy mode")
}

// boolSetting reads a true or false setting of cms from REEARTH_CMS_<KEY>,
// then cms.<key> in .reearth.yaml. what names it for the error.
func boolSetting(f *core.Factory, key, what string) (bool, error) {
	v := strings.ToLower(strings.TrimSpace(f.ProjectValue(Product{}, key, "")))
	switch v {
	case "", "0", "false", "no", "off":
		return false, nil
	case "1", "true", "yes", "on":
		return true, nil
	}
	return false, cmdutil.NewError(cmdutil.ExitUsage, "cms."+key+"_invalid",
		fmt.Sprintf("%s must be true or false, not %q", what, v),
		fmt.Sprintf("fix %s or cms.%s in .reearth.yaml", core.ProductEnv(Product{}, strings.ToUpper(key)), key))
}

// checkLegacy refuses action in legacy mode, for what a legacy server has no
// route for.
func checkLegacy(f *core.Factory, action string) error {
	legacy, err := legacyMode(f)
	if err != nil || !legacy {
		return err
	}
	return legacyUnsupported(action)
}

func legacyUnsupported(action string) error {
	return cmdutil.NewError(cmdutil.ExitError, "cms.legacy_unsupported",
		action+" is not available in legacy mode: the legacy CMS API has no route for it",
		"legacy mode is on through REEARTH_CMS_LEGACY or cms.legacy in .reearth.yaml")
}

// withLegacyPaths returns a copy of hc that sends the requests to the API at
// base to the legacy paths.
func withLegacyPaths(hc *http.Client, base string) (*http.Client, error) {
	u, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	c := *hc
	next := c.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	c.Transport = legacyTransport{next: next, host: u.Host, prefix: strings.TrimRight(u.EscapedPath(), "/") + "/api/"}
	return &c, nil
}

// legacyTransport rewrites the path of each request to the API. Requests to
// other hosts, such as a storage host, pass through as they are.
type legacyTransport struct {
	next http.RoundTripper
	// host is the API's host, and prefix the escaped path its routes start
	// at, ending in "/".
	host, prefix string
}

func (t legacyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	escaped := req.URL.EscapedPath()
	if req.URL.Host != t.host || !strings.HasPrefix(escaped, t.prefix) {
		return t.next.RoundTrip(req)
	}
	segs, err := legacyPath(req.Method, strings.Split(strings.TrimPrefix(escaped, t.prefix), "/"))
	var raw, path string
	if err == nil {
		raw = t.prefix + strings.Join(segs, "/")
		path, err = url.PathUnescape(raw)
	}
	if err != nil {
		// A RoundTripper closes the body even when it sends nothing; a
		// streamed one would otherwise block its writer.
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	r := req.Clone(req.Context())
	r.URL.Path, r.URL.RawPath = path, raw
	return t.next.RoundTrip(r)
}

// legacyPath maps the segments of a workspace-scoped path, after /api/, to
// those of the legacy path of the same operation:
//
//	{ws}/projects[/{p}]                       the same
//	{ws}/projects/{p}/models[/{m}[/...]]      projects/{p}/models[/{m}[/...]]
//	{ws}/projects/{p}/models/{m}/import|copy  models/{m}/import|copy
//	{ws}/projects/{p}/models/{m}/items/{i}... items/{i}...
//	{ws}/projects/{p}/schemata/{s}/...        schemata/{s}/...
//	{ws}/projects/{p}/assets[/uploads]        projects/{p}/assets[/uploads]
//	{ws}/projects/{p}/assets/{a}...           assets/{a}...
//	{ws}/projects/{p}/...                     projects/{p}/...
//
// The legacy import and copy routes take the model's ID only, not its key.
// The key is not looked up first: that would be a second request, in the
// commands, for a server that is going away; the help says to pass the ID.
// It returns an error for an operation the legacy API has no route for.
func legacyPath(method string, segs []string) ([]string, error) {
	// The project routes were under the workspace before the others were.
	if len(segs) < 4 || segs[1] != "projects" {
		return segs, nil
	}
	project, rest := segs[1:3], segs[3:]
	scoped := func() []string { return append(append([]string{}, project...), rest...) }
	switch rest[0] {
	case "models":
		if len(rest) < 3 {
			return scoped(), nil
		}
		switch rest[2] {
		case "import", "copy":
			return rest, nil
		case "items":
			if len(rest) == 3 {
				return scoped(), nil
			}
			// items/filter, the search by POST, and unpublish came with or
			// after the workspace-scoped API.
			if len(rest) == 4 && rest[3] == "filter" && method == http.MethodPost {
				return nil, legacyUnsupported("item search by POST")
			}
			if len(rest) == 5 && rest[4] == "unpublish" && method == http.MethodPost {
				return nil, legacyUnsupported("item unpublish")
			}
			return rest[2:], nil
		}
		return scoped(), nil
	case "schemata":
		return rest, nil
	case "assets":
		if len(rest) == 1 {
			// Deleting several assets is DELETE /assets.
			if method == http.MethodDelete {
				return rest, nil
			}
			return scoped(), nil
		}
		if len(rest) == 2 && rest[1] == "uploads" && method == http.MethodPost {
			return scoped(), nil
		}
		return rest, nil
	}
	return scoped(), nil
}
