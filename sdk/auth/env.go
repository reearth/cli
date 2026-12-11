// Package auth implements login flows (loopback + PKCE, device code), multi-account
// token management and transparent refresh for Re:Earth's Auth0 tenant.
package auth

import (
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"

	"golang.org/x/oauth2"

	"github.com/reearth/cli/sdk/build"
	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/config"
	"github.com/reearth/cli/sdk/envvar"
)

// Built-in environments. Values are public (native app client IDs are not
// secrets) but are injected at release time so that they live in one place:
//
//	-ldflags "-X github.com/reearth/cli/sdk/auth.prodDomain=..."
var (
	prodDomain      string
	prodClientID    string
	prodAudience    string
	stagingDomain   string
	stagingClientID string
	stagingAudience string
)

const (
	EnvProd    = "prod"
	EnvStaging = "staging"
)

// Env is a resolved authentication environment.
type Env struct {
	Name     string
	Domain   string // e.g. https://auth.reearth.io
	ClientID string
	Audience string
	// ProductURLs overrides product base URLs (from user-defined envs).
	ProductURLs map[string]string
}

// Scopes requested at login. offline_access yields a refresh token.
var Scopes = []string{"openid", "profile", "email", "offline_access"}

func builtinEnvs() map[string]*Env {
	return map[string]*Env{
		EnvProd:    {Name: EnvProd, Domain: prodDomain, ClientID: prodClientID, Audience: prodAudience},
		EnvStaging: {Name: EnvStaging, Domain: stagingDomain, ClientID: stagingClientID, Audience: stagingAudience},
	}
}

// EnvNames lists the built-in and user-defined environment names.
func EnvNames(cfg *config.Config) []string {
	names := []string{EnvProd, EnvStaging}
	var custom []string
	for n := range cfg.Envs {
		if n != EnvProd && n != EnvStaging {
			custom = append(custom, n)
		}
	}
	sort.Strings(custom)
	return append(names, custom...)
}

// ResolveEnv returns the environment by name. User-defined envs in the config
// override built-ins. In development builds, REEARTH_AUTH_DOMAIN /
// REEARTH_AUTH_CLIENT_ID / REEARTH_AUTH_AUDIENCE override any env; release
// builds ignore them.
func ResolveEnv(cfg *config.Config, name string) (*Env, error) {
	if name == "" {
		name = EnvProd
	}
	var env *Env
	// from says where the domain is set, for the error about an insecure one.
	var from string
	if c, ok := cfg.Envs[name]; ok {
		env = &Env{Name: name, Domain: c.Auth.Domain, ClientID: c.Auth.ClientID, Audience: c.Auth.Audience, ProductURLs: map[string]string{}}
		for p, pc := range c.Products {
			env.ProductURLs[p] = pc.BaseURL
		}
		from = "envs." + name + ".auth.domain in " + config.Path()
	} else if b, ok := builtinEnvs()[name]; ok {
		env = b
		from = "this build"
	} else {
		return nil, cmdutil.NewError(cmdutil.ExitUsage, "env.unknown",
			fmt.Sprintf("unknown environment %q", name),
			"known environments: "+strings.Join(EnvNames(cfg), ", "))
	}
	dev := build.IsDev()
	if dev {
		if v := envvar.Get("REEARTH_AUTH_DOMAIN"); v != "" {
			env.Domain = v
			from = "REEARTH_AUTH_DOMAIN"
		}
		if v := envvar.Get("REEARTH_AUTH_CLIENT_ID"); v != "" {
			env.ClientID = v
		}
		if v := envvar.Get("REEARTH_AUTH_AUDIENCE"); v != "" {
			env.Audience = v
		}
	}
	if env.Domain == "" || env.ClientID == "" {
		hint := "define envs." + name + " in " + config.Path()
		if dev {
			hint = "set REEARTH_AUTH_DOMAIN and REEARTH_AUTH_CLIENT_ID, or " + hint
		}
		return nil, cmdutil.NewError(cmdutil.ExitError, "env.not_configured",
			fmt.Sprintf("environment %q is not configured in this build", name), hint)
	}
	env.Domain = normalizeDomain(env.Domain)
	// Every request to the auth server carries a code or a token. This also
	// stops token accounts on such an environment, which never call it; an
	// http:// environment is refused as a whole rather than in part.
	if !SecureURL(env.Domain) {
		return nil, InsecureURLError("env.insecure_url", fmt.Sprintf("the auth domain of environment %q", name), env.Domain, from)
	}
	return env, nil
}

// SecureURL reports whether credentials may be sent to raw: an https:// URL,
// or an http:// one whose host is a loopback address, such as a mock server
// on this machine.
func SecureURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return true
	case "http":
		return isLoopback(u.Hostname())
	}
	return false
}

// InsecureURLError is the error for a URL that SecureURL refuses. what names
// the URL, and from where it is set, for the hint.
func InsecureURLError(code, what, raw, from string) error {
	shown := raw
	if u, err := url.Parse(raw); err == nil {
		shown = u.Redacted()
	}
	return cmdutil.NewError(cmdutil.ExitError, code,
		fmt.Sprintf("%s is %s; credentials are sent only to https:// URLs", what, shown),
		"set an https:// URL in "+from+" (http:// works only for localhost)")
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func normalizeDomain(d string) string {
	d = strings.TrimRight(d, "/")
	if l := strings.ToLower(d); !strings.HasPrefix(l, "https://") && !strings.HasPrefix(l, "http://") {
		d = "https://" + d
	}
	return d
}

// OAuth2Config returns the oauth2 configuration for this environment.
func (e *Env) OAuth2Config(redirectURL string) *oauth2.Config {
	return &oauth2.Config{
		ClientID: e.ClientID,
		Endpoint: oauth2.Endpoint{
			AuthURL:       e.Domain + "/authorize",
			TokenURL:      e.Domain + "/oauth/token",
			DeviceAuthURL: e.Domain + "/oauth/device/code",
			AuthStyle:     oauth2.AuthStyleInParams,
		},
		RedirectURL: redirectURL,
		Scopes:      Scopes,
	}
}
