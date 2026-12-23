package cms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	cmsapi "github.com/reearth/reearth-cms-api/go"
	"github.com/reearth/reearth-cms-api/go/cmsoapi"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/core"
)

// globalOptions holds the flags every cms command shares.
type globalOptions struct {
	project, workspace string
}

// requireProject returns the project from -p, then as
// core.Factory.ResolveProject finds it.
func (o *globalOptions) requireProject(f *core.Factory) (string, error) {
	if o.project != "" {
		return o.project, nil
	}
	d := f.ResolveProject(Product{}, o.workspace)
	if d.Value != "" {
		return d.Value, nil
	}
	return "", core.MissingDefault("a project", "-p", "reearth cms set project <id>", d)
}

// requireWorkspace returns the workspace from -w, then as
// core.Factory.ResolveDefault finds it.
func (o *globalOptions) requireWorkspace(f *core.Factory) (string, error) {
	if o.workspace != "" {
		return o.workspace, nil
	}
	d := f.ResolveDefault(Product{}, "workspace")
	if d.Value != "" {
		return d.Value, nil
	}
	return "", core.MissingDefault("a workspace", "-w", "reearth cms set workspace <id>", d)
}

// client returns a CMS SDK client that calls the API through the
// authenticated HTTP client. The SDK is given no token: it sets an empty
// bearer header, which the authenticated client replaces.
func (o *globalOptions) client(ctx context.Context, f *core.Factory) (*cmsapi.CMS, error) {
	return o.clientWith(ctx, f, nil)
}

// clientWith is client with the authenticated HTTP client passed through
// wrap, when wrap is not nil.
func (o *globalOptions) clientWith(ctx context.Context, f *core.Factory, wrap func(*http.Client) *http.Client) (*cmsapi.CMS, error) {
	t, err := o.connect(ctx, f, true, wrap)
	if err != nil {
		return nil, err
	}
	c, err := cmsapi.New(t.base, "")
	if err != nil {
		return nil, err
	}
	// The SDK builds the workspace-scoped paths when given the workspace, and
	// needs the project for an item or asset by ID.
	return c.WithHTTPClient(t.hc).WithWorkspace(t.ws).WithProject(t.project), nil
}

// target is what both API clients are built from: the workspace and project
// to call the API with, the authenticated HTTP client and the API's base URL.
type target struct {
	ws, project, base string
	hc                *http.Client
}

// connect resolves the target. withProject says the command works in a
// project, which is then required; wrap, when not nil, is given the HTTP
// client to wrap.
//
// In legacy mode the HTTP client sends the legacy paths (see legacyTransport).
// Those have no workspace below a project, so a command in a project then
// needs none; the project routes themselves keep it.
func (o *globalOptions) connect(ctx context.Context, f *core.Factory, withProject bool, wrap func(*http.Client) *http.Client) (*target, error) {
	legacy, err := legacyMode(f)
	if err != nil {
		return nil, err
	}
	t := &target{}
	if t.ws, err = o.requireWorkspace(f); err != nil {
		if !legacy || !withProject {
			return nil, err
		}
		t.ws = legacyWorkspace
	}
	if withProject {
		if t.project, err = o.requireProject(f); err != nil {
			return nil, err
		}
	}
	if t.hc, err = f.HTTPClient(ctx, Product{}); err != nil {
		return nil, err
	}
	if t.base, err = f.BaseURL(Product{}); err != nil {
		return nil, err
	}
	if t.hc, err = withAPICheck(t.hc, t.base); err != nil {
		return nil, err
	}
	if legacy {
		if t.hc, err = withLegacyPaths(t.hc, t.base); err != nil {
			return nil, err
		}
	}
	if wrap != nil {
		t.hc = wrap(t.hc)
	}
	return t, nil
}

// api is the client generated from the integration API's OpenAPI document,
// with the workspace and, when the command needs it, the project to call it
// with. Commands the hand-written SDK client does not cover use it.
type api struct {
	*cmsoapi.ClientWithResponses
	ws, project string
}

// api returns the generated client. It needs a workspace, and a project when
// withProject is set; see connect for legacy mode.
func (o *globalOptions) api(ctx context.Context, f *core.Factory, withProject bool) (*api, error) {
	return o.apiWith(ctx, f, withProject, nil)
}

// apiWith is api with the authenticated HTTP client passed through wrap,
// when wrap is not nil.
func (o *globalOptions) apiWith(ctx context.Context, f *core.Factory, withProject bool, wrap func(*http.Client) *http.Client) (*api, error) {
	t, err := o.connect(ctx, f, withProject, wrap)
	if err != nil {
		return nil, err
	}
	// The document's paths start at the workspace; the API serves them
	// under /api, as the hand-written client does.
	c, err := cmsoapi.NewClientWithResponses(strings.TrimRight(t.base, "/")+"/api", cmsoapi.WithHTTPClient(t.hc))
	if err != nil {
		return nil, err
	}
	return &api{ClientWithResponses: c, ws: t.ws, project: t.project}, nil
}

// apiScope tells the requests to the API from those to other hosts, such as
// a storage host.
type apiScope struct {
	// base is the API's base URL, host its host, and prefix the escaped path
	// its routes start at, ending in "/".
	base, host, prefix string
}

func newAPIScope(base string) (apiScope, error) {
	u, err := url.Parse(base)
	if err != nil {
		return apiScope{}, err
	}
	return apiScope{base: base, host: u.Host, prefix: strings.TrimRight(u.EscapedPath(), "/") + "/api/"}, nil
}

func (s apiScope) has(req *http.Request) bool {
	return req.URL.Host == s.host && strings.HasPrefix(req.URL.EscapedPath(), s.prefix)
}

// withTransport returns a copy of hc whose transport is wrap of its own.
func withTransport(hc *http.Client, wrap func(http.RoundTripper) http.RoundTripper) *http.Client {
	c := *hc
	next := c.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	c.Transport = wrap(next)
	return &c
}

// withAPICheck returns a copy of hc that fails a request to the API at base
// when what answers is not the API (see apiCheckTransport).
func withAPICheck(hc *http.Client, base string) (*http.Client, error) {
	scope, err := newAPIScope(base)
	if err != nil {
		return nil, err
	}
	return withTransport(hc, func(next http.RoundTripper) http.RoundTripper {
		return apiCheckTransport{next: next, scope: scope}
	}), nil
}

// apiCheckTransport fails a request to the API that an HTML page answers with
// success. The API never does that; a web app does, for any path, when the
// base URL is its own and not the API's. Without this, the clients report
// only that the body is not JSON. An HTML error page is left to its status.
type apiCheckTransport struct {
	next  http.RoundTripper
	scope apiScope
}

func (t apiCheckTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := t.next.RoundTrip(req)
	if err != nil || !t.scope.has(req) || res.StatusCode < 200 || res.StatusCode >= 300 {
		return res, err
	}
	if ct, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type")); ct != "text/html" {
		return res, nil
	}
	_ = res.Body.Close()
	return nil, cmdutil.NewError(cmdutil.ExitError, "cms.not_api",
		fmt.Sprintf("%s answered with an HTML page, not the CMS API", t.scope.base),
		"the base URL may be that of the CMS web app, not of its API; check REEARTH_CMS_BASE_URL, or the cms base_url of the environment in the config file")
}

// checkStatus turns a failed response of the generated client into the
// CLI's errors, by its status code and body.
func checkStatus(code int, body []byte, what string) error {
	if code >= 200 && code < 300 {
		return nil
	}
	msg := strings.Join(strings.Fields(string(body)), " ")
	if r := []rune(msg); len(r) > 200 {
		msg = string(r[:200]) + "…"
	}
	if msg == "" {
		msg = http.StatusText(code)
	}
	return statusError(code, fmt.Errorf("code=%d, %s", code, msg), body, what)
}

// unexpectedResponse reports a successful response the generated client
// could not read.
func unexpectedResponse(what string) error {
	return cmdutil.NewError(cmdutil.ExitError, "cms.unexpected_response",
		fmt.Sprintf("%s: the CMS API returned a response that is not the expected JSON", what), "")
}

// storageClient is for asset files on storage hosts: signed upload URLs and
// asset URLs. It carries no credentials, so the CMS token never leaves the
// API, and no overall timeout, so large files are not cut off.
func storageClient(f *core.Factory) *http.Client {
	return withoutTimeout(f.PublicHTTPClient())
}

// withoutTimeout returns a copy of hc with no overall timeout, for requests
// that carry a file of any size.
func withoutTimeout(hc *http.Client) *http.Client {
	c := *hc
	c.Timeout = 0
	return &c
}

// withContentLength returns a copy of hc that sends request bodies with a
// known length of size bytes. The SDK builds upload requests from an
// io.Reader, which would otherwise go out chunked, and storage hosts such as
// S3 reject chunked PUTs to signed URLs. A negative size, for a body of
// unknown length, leaves hc as it is.
func withContentLength(hc *http.Client, size int64) *http.Client {
	if size < 0 {
		return hc
	}
	c := *hc
	next := c.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	c.Transport = contentLengthTransport{next: next, size: size}
	return &c
}

type contentLengthTransport struct {
	next http.RoundTripper
	size int64
}

func (t contentLengthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body == nil || req.Body == http.NoBody || req.ContentLength > 0 {
		return t.next.RoundTrip(req)
	}
	r := req.Clone(req.Context())
	r.ContentLength = t.size
	if t.size == 0 {
		r.Body = http.NoBody
	}
	return t.next.RoundTrip(r)
}

// reStatus finds the status code in an SDK error. The SDK reports a status
// other than 404 only in its message ("failed to request: code=401, ...").
var reStatus = regexp.MustCompile(`code=(\d{3})`)

// reBody finds the response body in an SDK error ("..., body={...}").
var reBody = regexp.MustCompile(`(?s)body=(.*)$`)

// apiError gives SDK errors the CLI's error codes and exit codes.
func apiError(err error, what string) error {
	// An error of the CLI's own, from one of the transports, says it all.
	var ce *cmdutil.Error
	if errors.As(err, &ce) {
		return ce
	}
	if errors.Is(err, cmsapi.ErrNotFound) {
		return statusError(http.StatusNotFound, err, nil, what)
	}
	var code int
	if m := reStatus.FindStringSubmatch(err.Error()); m != nil {
		code, _ = strconv.Atoi(m[1])
	}
	var body []byte
	if m := reBody.FindStringSubmatch(err.Error()); m != nil {
		body = []byte(m[1])
	}
	return statusError(code, err, body, what)
}

// statusError gives a failed request, by its HTTP status (0 when there was
// none), the CLI's error codes and exit codes. body is the response body,
// if any; a 400 that lists the fields that failed validation names them.
func statusError(code int, err error, body []byte, what string) error {
	switch code {
	case http.StatusNotFound:
		return cmdutil.NotFoundf("%s not found", what)
	case http.StatusUnauthorized, http.StatusForbidden:
		return &cmdutil.Error{Exit: cmdutil.ExitAuth, Code: "auth.rejected", Err: err,
			Message: fmt.Sprintf("the CMS API rejected the credentials for %s", what),
			Hint:    "check that the account can access it, sign in again with `reearth login`, or check the integration token"}
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		// Only item and model-import requests have fields; for the others,
		// such as project or model create, the server's message says what
		// was wrong.
		msg, hint := fmt.Sprintf("the CMS API refused the request for %s: %v", what, err), ""
		if d := validationDetails(body); d != "" {
			msg = fmt.Sprintf("the CMS API refused the request for %s: %s", what, d)
			hint = "check the field keys, types and values against the model's schema"
		}
		return &cmdutil.Error{Exit: cmdutil.ExitUsage, Code: "cms.invalid_input", Err: err,
			Message: msg, Hint: hint}
	}
	return &cmdutil.Error{Exit: cmdutil.ExitError, Code: "cms.request_failed", Err: err,
		Message: fmt.Sprintf("%s: %v", what, err)}
}

// validationDetails reads a FieldValidationError body, which the CMS API
// returns for a 400 on item create, item update and model import, as
// "<error>: <field>: <code> (<detail>); ...". It returns "" when the body
// names no fields.
func validationDetails(body []byte) string {
	var v cmsoapi.FieldValidationError
	if json.Unmarshal(body, &v) != nil || v.Details == nil || len(*v.Details) == 0 {
		return ""
	}
	parts := make([]string, 0, len(*v.Details))
	for _, d := range *v.Details {
		s := d.Code
		if d.Field != nil && *d.Field != "" {
			s = *d.Field + ": " + s
		}
		if d.Detail != nil && *d.Detail != "" {
			s += " (" + *d.Detail + ")"
		}
		parts = append(parts, s)
	}
	msg := strings.Join(parts, "; ")
	if v.Error != "" {
		msg = v.Error + ": " + msg
	}
	return msg
}

// checkSafeMode refuses action when safe mode is on.
func checkSafeMode(f *core.Factory, action string) error {
	on, err := boolSetting(f, "safe_mode", "safe mode")
	if err != nil || !on {
		return err
	}
	return cmdutil.NewError(cmdutil.ExitError, "cms.safe_mode",
		action+" is disabled in safe mode",
		"safe mode is on through REEARTH_CMS_SAFE_MODE or cms.safe_mode in .reearth.yaml")
}
