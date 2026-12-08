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
	// "<product> set" or as the account's workspace. Such a value belongs to
	// the account's credentials, so a product token from the environment
	// may want to ignore it.
	Account bool `json:"-"`
}

// ResolveDefault returns a product default, without a flag, in this order:
//
//  1. REEARTH_<PRODUCT>_<KEY>
//  2. <product>.<key> in .reearth.yaml (for "workspace", then workspace)
//  3. the value saved with "<product> set" for the account
//  4. for "workspace", the account's workspace
//
// It returns a zero Default when none is set.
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

// SavedDefault returns the value saved with "<product> set" for the account
// this command runs as, or "".
func (f *Factory) SavedDefault(p Product, key string) string {
	r, err := f.Account()
	if err != nil || r.Account == nil {
		return ""
	}
	return r.Account.Defaults[p.Name()][key]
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
