package cms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	cmsapi "github.com/reearth/reearth-cms-api/go"
	"github.com/reearth/reearth-cms-api/go/cmsoapi"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/core"
	"github.com/reearth/cli/sdk/envvar"
)

// globalOptions holds the flags every cms command shares.
type globalOptions struct {
	project, workspace string
}

// requireProject returns the project from -p, then as defaultValue finds it.
func (o *globalOptions) requireProject(f *core.Factory) (string, error) {
	if o.project != "" {
		return o.project, nil
	}
	if p := defaultValue(f, "project"); p != "" {
		return p, nil
	}
	return "", cmdutil.NoInputError("a project", "-p, or save one with `reearth cms set project <id>`")
}

// requireWorkspace returns the workspace from -w, then as defaultValue finds it.
func (o *globalOptions) requireWorkspace(f *core.Factory) (string, error) {
	if o.workspace != "" {
		return o.workspace, nil
	}
	if ws := defaultValue(f, "workspace"); ws != "" {
		return ws, nil
	}
	return "", cmdutil.NoInputError("a workspace", "-w, or save one with `reearth cms set workspace <id>`")
}

// defaultValue returns a default as core.Factory.ResolveDefault finds it:
// REEARTH_CMS_<KEY>, .reearth.yaml, "reearth cms set", then for the
// workspace the account's. Values saved on the account are skipped when
// REEARTH_CMS_TOKEN authenticates the request instead of the account, so the
// token and the workspace or project never come from different principals.
func defaultValue(f *core.Factory, key string) string {
	d := f.ResolveDefault(Product{}, key)
	if d.Account && envvar.Get(core.ProductEnv(Product{}, "TOKEN")) != "" {
		return ""
	}
	return d.Value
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
	ws, err := o.requireWorkspace(f)
	if err != nil {
		return nil, err
	}
	project, err := o.requireProject(f)
	if err != nil {
		return nil, err
	}
	hc, err := f.HTTPClient(ctx, Product{})
	if err != nil {
		return nil, err
	}
	if wrap != nil {
		hc = wrap(hc)
	}
	base, err := f.BaseURL(Product{})
	if err != nil {
		return nil, err
	}
	c, err := cmsapi.New(base, "")
	if err != nil {
		return nil, err
	}
	// The API serves workspace-scoped paths only: the SDK takes them when
	// given the workspace, and needs the project for an item or asset by ID.
	return c.WithHTTPClient(hc).WithWorkspace(ws).WithProject(project), nil
}

// api is the client generated from the integration API's OpenAPI document,
// with the workspace and, when the command needs it, the project to call it
// with. Commands the hand-written SDK client does not cover use it.
type api struct {
	*cmsoapi.ClientWithResponses
	ws, project string
}

// api returns the generated client. It calls the workspace-scoped API, so it
// needs a workspace, and a project when withProject is set.
func (o *globalOptions) api(ctx context.Context, f *core.Factory, withProject bool) (*api, error) {
	ws, err := o.requireWorkspace(f)
	if err != nil {
		return nil, err
	}
	var project string
	if withProject {
		if project, err = o.requireProject(f); err != nil {
			return nil, err
		}
	}
	hc, err := f.HTTPClient(ctx, Product{})
	if err != nil {
		return nil, err
	}
	base, err := f.BaseURL(Product{})
	if err != nil {
		return nil, err
	}
	// The document's paths start at the workspace; the API serves them
	// under /api, as the hand-written client does.
	c, err := cmsoapi.NewClientWithResponses(strings.TrimRight(base, "/")+"/api", cmsoapi.WithHTTPClient(hc))
	if err != nil {
		return nil, err
	}
	return &api{ClientWithResponses: c, ws: ws, project: project}, nil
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
	v := strings.ToLower(strings.TrimSpace(f.ProjectValue(Product{}, "safe_mode", "")))
	switch v {
	case "", "0", "false", "no", "off":
		return nil
	case "1", "true", "yes", "on":
		return cmdutil.NewError(cmdutil.ExitError, "cms.safe_mode",
			action+" is disabled in safe mode",
			"safe mode is on through REEARTH_CMS_SAFE_MODE or cms.safe_mode in .reearth.yaml")
	}
	return cmdutil.NewError(cmdutil.ExitUsage, "cms.safe_mode_invalid",
		fmt.Sprintf("safe mode must be true or false, not %q", v),
		"fix REEARTH_CMS_SAFE_MODE or cms.safe_mode in .reearth.yaml")
}
