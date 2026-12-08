package core

import (
	"fmt"
	"strings"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/envvar"
)

// Default is a product default, such as the workspace, and where it came from.
type Default struct {
	Value string `json:"value"`
	// From names the source: an environment variable, a .reearth.yaml path,
	// or "account <name>".
	From string `json:"from,omitempty"`
	// Account is true when the value is saved on the account, by
	// "<product> set" or as the account's workspace.
	Account bool `json:"-"`
	// Unused says why values saved on the account are not used, when they
	// are not, for hints. It is set only when Value is "".
	Unused string `json:"-"`
}

// ResolveDefault returns a product default, without a flag, in this order:
//
//  1. REEARTH_<PRODUCT>_<KEY>
//  2. <product>.<key> in .reearth.yaml (for "workspace", then workspace)
//  3. the value saved with "<product> set" for the account
//  4. for "workspace", the account's workspace
//
// 3 and 4 are skipped when REEARTH_<PRODUCT>_TOKEN authenticates the
// product's requests instead of the account (see HTTPClient), so the token
// and the workspace or project never come from different principals.
// It returns a Default with no Value when none is set. For the project, use
// ResolveProject, which also checks it goes with the workspace.
func (f *Factory) ResolveDefault(p Product, key string) Default {
	env := ProductEnv(p, strings.ToUpper(key))
	if v := envvar.Get(env); v != "" {
		return Default{Value: v, From: env}
	}
	if proj := f.OptionalProject(); proj != nil {
		if v, ok := proj.Value(p.Name(), key); ok && v != "" {
			return Default{Value: v, From: proj.Path()}
		}
		if key == "workspace" && proj.Workspace != "" {
			return Default{Value: proj.Workspace, From: proj.Path()}
		}
	}
	if tok := AccountDefaultsIgnoredBy(p); tok != "" {
		return Default{Unused: tok + " is set, so values saved on the account are not used"}
	}
	r, err := f.Account()
	if err != nil || r.Account == nil || r.Name == "" {
		return Default{}
	}
	if v := r.Account.Defaults[p.Name()][key]; v != "" {
		return Default{Value: v, From: "account " + r.Name, Account: true}
	}
	if key == "workspace" && r.Account.Workspace != "" {
		return Default{Value: r.Account.Workspace, From: "account " + r.Name, Account: true}
	}
	return Default{}
}

// ResolveProject returns the default project as ResolveDefault does, given
// the value of the workspace flag. A project saved on the account is an ID
// or alias in the workspace saved with it, so it is used only with that
// workspace: when the workspace comes from the flag, the environment or
// .reearth.yaml instead, the saved project is skipped.
func (f *Factory) ResolveProject(p Product, workspaceFlag string) Default {
	d := f.ResolveDefault(p, "project")
	if !d.Account {
		return d
	}
	from := ""
	if workspaceFlag != "" {
		from = "--workspace"
	} else if ws := f.ResolveDefault(p, "workspace"); ws.Value != "" && !ws.Account {
		from = ws.From
	}
	if from == "" {
		return d
	}
	return Default{Unused: fmt.Sprintf("the saved project %s goes with the saved workspace, and the workspace comes from %s", d.Value, from)}
}

// MissingDefault is the error for a workspace or project that no flag or
// default gives. what is "a workspace" or "a project", flag the flag to pass,
// setCmd the command that saves one, and d what was resolved.
func MissingDefault(what, flag, setCmd string, d Default) error {
	hint := fmt.Sprintf("pass %s, or save one with `%s`", flag, setCmd)
	if d.Unused != "" {
		hint = fmt.Sprintf("pass %s (%s)", flag, d.Unused)
	}
	return &cmdutil.Error{Exit: cmdutil.ExitUsage, Code: "input_required", Message: what + " is required", Hint: hint}
}

// AccountDefaultsIgnoredBy returns REEARTH_<PRODUCT>_TOKEN when it is set,
// so that ResolveDefault skips the values saved on the account, or "".
func AccountDefaultsIgnoredBy(p Product) string {
	if env := ProductEnv(p, "TOKEN"); envvar.Get(env) != "" {
		return env
	}
	return ""
}

// SavedDefault returns the value saved with "<product> set" for the account
// this command runs as, or "".
func (f *Factory) SavedDefault(p Product, key string) string {
	r, err := f.Account()
	if err != nil || r.Account == nil {
		return ""
	}
	return r.Account.Defaults[p.Name()][key]
}

// AccountWorkspace returns the workspace saved on the account for a
// product: the one saved with "<product> set", else the account's, or "".
func (f *Factory) AccountWorkspace(p Product) string {
	if ws := f.SavedDefault(p, "workspace"); ws != "" {
		return ws
	}
	if r, err := f.Account(); err == nil && r.Account != nil {
		return r.Account.Workspace
	}
	return ""
}

// SaveDefault saves a product default on the account this command runs as,
// or removes it when value is "". It returns the account's name.
func (f *Factory) SaveDefault(p Product, key, value string) (string, error) {
	r, err := f.Account()
	if err != nil {
		return "", err
	}
	if r.Name == "" {
		return "", cmdutil.NewError(cmdutil.ExitUsage, "defaults.no_account",
			fmt.Sprintf("defaults are saved on an account, and this command runs as %s", r.DisplayName()),
			"set "+ProductEnv(p, strings.ToUpper(key))+" instead, or sign in with `"+f.AppName+" login`")
	}
	cfg, err := f.Config()
	if err != nil {
		return "", err
	}
	acc := cfg.Accounts[r.Name]
	if acc == nil { // Resolve found it, so this does not happen
		return "", fmt.Errorf("account %q not found", r.Name)
	}
	if value == "" {
		delete(acc.Defaults[p.Name()], key)
		if len(acc.Defaults[p.Name()]) == 0 {
			delete(acc.Defaults, p.Name())
		}
	} else {
		if acc.Defaults == nil {
			acc.Defaults = map[string]map[string]string{}
		}
		if acc.Defaults[p.Name()] == nil {
			acc.Defaults[p.Name()] = map[string]string{}
		}
		acc.Defaults[p.Name()][key] = value
	}
	if err := cfg.Save(); err != nil {
		return "", err
	}
	return r.Name, nil
}
