// Package cms is the Re:Earth CMS product CLI. It works as `reearth cms` and
// as `reearth-cms`. API calls go through the CMS Go SDK
// (github.com/reearth/reearth-cms-api/go) with the SDK's authenticated client.
package cms

import (
	"github.com/spf13/cobra"

	"github.com/reearth/cli/sdk/auth"
	"github.com/reearth/cli/sdk/core"
	"github.com/reearth/cli/sdk/corecmd"
)

const defaultBaseURL = "https://api.cms.reearth.io"

type Product struct{}

var _ core.APIProduct = Product{}

func (Product) Name() string { return "cms" }
func (Product) Short() string {
	return "Manage Re:Earth CMS projects, models, items, assets and comments"
}

func (Product) BaseURL(*auth.Env) string { return defaultBaseURL }

func (p Product) Command(f *core.Factory) *cobra.Command {
	o := &globalOptions{}
	cmd := &cobra.Command{
		Use:   "cms",
		Short: p.Short(),
		Long: `Read and write Re:Earth CMS content through the integration API.

A workspace holds projects. A project (an ID or its alias) holds models and
assets. A model (an ID or its key) defines fields, and each of its items
holds a value for every field; a model can also define metadata fields.
Items and assets take comments. For the field types and what they hold,
search the documentation: ` + "`reearth docs search \"CMS フィールド\"`" + `.

Commands run as the account you signed in with (` + "`reearth login`" + `). An
integration token also works: ` + "`reearth login --with-token --product cms`" + `, or
REEARTH_CMS_TOKEN. Every command needs a workspace (an ID or its alias),
but see legacy mode below.
Commands on models, fields, items, assets and comments also need a project;
project get, update and delete take it as an argument. Pass -w and -p, or
save them on the account with ` + "`reearth cms set workspace <id>`" + ` and
` + "`reearth cms set project <id>`" + `. REEARTH_CMS_WORKSPACE and
REEARTH_CMS_PROJECT, and cms.workspace and cms.project in .reearth.yaml, come
before saved values; without any, the workspace is the account's. Run
` + "`reearth cms set`" + ` to see which are set. With REEARTH_CMS_TOKEN, values
saved on the account are not used.

REEARTH_CMS_BASE_URL sends the requests to another CMS server: an https://
URL, or http:// for localhost. For a server from before the API moved under
the workspace, turn on legacy mode with REEARTH_CMS_LEGACY=true or
"cms: {legacy: true}" in .reearth.yaml. Commands then call the paths without
the workspace, and only the project commands need a workspace, by its ID.
In legacy mode item unpublish is not available, model import and model copy
take the model's ID and not its key, and the server may refuse options it
does not know.

Safe mode refuses item update, item delete, item publish, item unpublish,
asset delete, model import with --strategy update or upsert, and project,
model, field and comment update and delete.
Turn it on with REEARTH_CMS_SAFE_MODE=true or "cms: {safe_mode: true}" in
.reearth.yaml, for example in a directory where agents work.`,
	}
	fl := cmd.PersistentFlags()
	fl.StringVarP(&o.project, "project", "p", "", "Project ID or alias (default: REEARTH_CMS_PROJECT, .reearth.yaml, then reearth cms set project)")
	fl.StringVarP(&o.workspace, "workspace", "w", "", "Workspace ID or alias (default: REEARTH_CMS_WORKSPACE, .reearth.yaml, reearth cms set workspace, then the account's workspace)")
	cmd.AddCommand(newCmdProject(f, o), newCmdModel(f, o), newCmdField(f, o), newCmdItem(f, o), newCmdAsset(f, o), newCmdComment(f, o))
	cmd.AddCommand(corecmd.NewCmdDefaults(f, p,
		corecmd.DefaultKey{Name: "workspace", Description: "Workspace ID or alias for every cms command"},
		corecmd.DefaultKey{Name: "project", Description: "Project ID or alias for every cms command but project list and project create"},
	)...)
	return cmd
}
