package corecmd

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/core"
	"github.com/reearth/cli/sdk/output"
)

// DefaultKey is a value that "<product> set" saves, such as the workspace.
type DefaultKey struct {
	Name        string
	Description string
}

// NewCmdDefaults returns "set" and "unset" for a product: they save and
// remove defaults, such as the workspace, on the account the command runs as.
func NewCmdDefaults(f *core.Factory, p core.Product, keys ...DefaultKey) []*cobra.Command {
	names := make([]string, len(keys))
	lines := make([]string, len(keys))
	for i, k := range keys {
		names[i] = k.Name
		lines[i] = fmt.Sprintf("  %-10s %s", k.Name, k.Description)
	}
	product := p.Name()
	cmdPath := f.AppName + " " + product
	if f.AppName == "reearth-"+product { // the standalone binary has no product level
		cmdPath = f.AppName
	}
	checkKey := func(key string) error {
		if !slices.Contains(names, key) {
			return cmdutil.FlagErrorf("unknown key %q (keys: %s)", key, strings.Join(names, ", "))
		}
		return nil
	}
	complete := func(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		var ks []string
		for _, k := range keys {
			ks = append(ks, k.Name+"\t"+k.Description)
		}
		return ks, cobra.ShellCompDirectiveNoFileComp
	}

	set := &cobra.Command{
		Use:   "set [<key> <value>]",
		Short: "Save a default, such as the workspace, or show the defaults",
		Long: fmt.Sprintf(`Save a default for %[1]s commands on the current account, so you need not
pass it each time. Without arguments, show each default and where it comes
from.

Keys:
%[2]s

A flag comes first, then the environment variable
%[3]s, then .reearth.yaml, then the saved default, and for
the workspace, last, the account's workspace. When %[6]s
authenticates instead of the account, the saved defaults and the account's
workspace are not used.

Saved defaults are kept in the config file, separately for each account, so
switching accounts with `+"`%[4]s use`"+` switches them too. Remove one with
`+"`%[5]s unset <key>`"+`.`,
			product, strings.Join(lines, "\n"), core.ProductEnv(p, "<KEY>"), f.AppName, cmdPath, core.ProductEnv(p, "TOKEN")),
		Example: fmt.Sprintf(`  $ %[1]s set workspace 01j...
  $ %[1]s set project my-project
  $ %[1]s set`, cmdPath),
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 0 && len(args) != 2 {
				return cmdutil.FlagErrorf("pass a key and a value, or nothing to show the defaults")
			}
			return nil
		},
		ValidArgsFunction: complete,
		RunE: func(cmd *cobra.Command, args []string) error {
			pr, err := f.Printer()
			if err != nil {
				return err
			}
			if len(args) == 0 {
				type row struct {
					Key   string `json:"key"`
					Value string `json:"value"`
					From  string `json:"from"`
				}
				rows := make([]row, len(keys))
				var unused []string
				for i, k := range keys {
					d := resolve(f, p, k.Name)
					rows[i] = row{k.Name, d.Value, d.From}
					if d.Unused != "" && !slices.Contains(unused, d.Unused) {
						unused = append(unused, d.Unused)
					}
				}
				return pr.Print(rows, func() error {
					cs := f.IO.Color()
					t := pr.Table("KEY", "VALUE", "FROM")
					for _, r := range rows {
						if r.Value == "" && pr.IsHuman() {
							t.Row(r.Key, output.Cell{Text: "not set", Style: cs.Dim}, "")
							continue
						}
						t.Row(r.Key, r.Value, output.Cell{Text: r.From, Style: cs.Dim})
					}
					if err := t.Render(); err != nil {
						return err
					}
					for _, u := range unused {
						f.IO.Hint("%s", u)
					}
					return nil
				})
			}
			key, value := args[0], strings.TrimSpace(args[1])
			if err := checkKey(key); err != nil {
				return err
			}
			if value == "" {
				return cmdutil.FlagErrorf("the value is empty; use `%s unset %s` to remove the default", cmdPath, key)
			}
			// A saved project is an ID or alias in the saved workspace, so a
			// new workspace drops it rather than pair it with the wrong one.
			dropped := ""
			if key == "workspace" && slices.Contains(names, "project") {
				if pj := f.SavedDefault(p, "project"); pj != "" && f.AccountWorkspace(p) != value {
					dropped = pj
				}
			}
			account, err := f.SaveDefault(p, key, value)
			if err != nil {
				return err
			}
			if dropped != "" {
				if _, err := f.SaveDefault(p, "project", ""); err != nil {
					return err
				}
			}
			return pr.Print(map[string]any{"key": key, "value": value, "account": account}, func() error {
				f.IO.Success("Set the %s %s to %s for account %s", product, key, f.IO.ErrColor().Bold(value), account)
				if dropped != "" {
					f.IO.Info("Unset the %s project %s, which was in the previous workspace", product, dropped)
				}
				warnOverridden(f, p, key)
				return nil
			})
		},
	}

	unset := &cobra.Command{
		Use:   "unset <key>",
		Short: "Remove a default saved with set",
		Long: `Remove a default saved with set. Removing the workspace also removes a
saved project, unless the account's workspace, which commands then use, is
the one the project was saved with.`,
		Example:           fmt.Sprintf("  $ %s unset project", cmdPath),
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: complete,
		RunE: func(cmd *cobra.Command, args []string) error {
			key := args[0]
			if err := checkKey(key); err != nil {
				return err
			}
			pr, err := f.Printer()
			if err != nil {
				return err
			}
			saved := f.SavedDefault(p, key)
			had := saved != ""
			// Without the saved workspace, commands fall back to the account's;
			// as with set, a saved project of another workspace goes too.
			dropped := ""
			if key == "workspace" && had && slices.Contains(names, "project") {
				if pj := f.SavedDefault(p, "project"); pj != "" {
					if r, err := f.Account(); err == nil && r.Account != nil && r.Account.Workspace != saved {
						dropped = pj
					}
				}
			}
			account, err := f.SaveDefault(p, key, "")
			if err != nil {
				return err
			}
			if dropped != "" {
				if _, err := f.SaveDefault(p, "project", ""); err != nil {
					return err
				}
			}
			return pr.Print(map[string]any{"key": key, "account": account, "unset": had}, func() error {
				if !had {
					f.IO.Info("No %s %s was set for account %s", product, key, account)
					return nil
				}
				f.IO.Success("Unset the %s %s for account %s", product, key, account)
				if dropped != "" {
					f.IO.Info("Unset the %s project %s, which was in the previous workspace", product, dropped)
				}
				return nil
			})
		},
	}
	return []*cobra.Command{set, unset}
}

// resolve returns what commands use for key, with no flags.
func resolve(f *core.Factory, p core.Product, key string) core.Default {
	if key == "project" {
		return f.ResolveProject(p, "")
	}
	return f.ResolveDefault(p, key)
}

// warnOverridden tells a person when a saved default is not what commands
// will use: an environment variable or .reearth.yaml comes first, or the
// account's values are not used (see core.Default.Unused).
func warnOverridden(f *core.Factory, p core.Product, key string) {
	d := resolve(f, p, key)
	switch {
	case d.Value != "" && !d.Account:
		f.IO.Warn("%s sets the %s to %s, which commands use instead", d.From, key, d.Value)
	case d.Unused != "":
		f.IO.Warn("%s", d.Unused)
	}
}
