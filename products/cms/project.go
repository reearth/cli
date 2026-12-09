package cms

import (
	"encoding/json"

	"github.com/reearth/reearth-cms-api/go/cmsoapi"
	"github.com/spf13/cobra"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/core"
	"github.com/reearth/cli/sdk/output"
)

func newCmdProject(f *core.Factory, o *globalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "project",
		Short: "List and create projects",
		Long: `List the projects of a workspace (-w), to find the project to pass to -p,
and create projects. A project is given by its ID or its alias.`,
	}
	cmd.AddCommand(newCmdProjectList(f, o), newCmdProjectCreate(f, o))
	return cmd
}

func newCmdProjectList(f *core.Factory, o *globalOptions) *cobra.Command {
	var lf listFlags
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the projects of a workspace",
		Example: `  $ reearth cms project list -w my-workspace
  $ reearth cms project list --keyword park --json=id,alias,name`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := lf.check(); err != nil {
				return err
			}
			c, err := o.api(cmd.Context(), f, false)
			if err != nil {
				return err
			}
			f.IO.StartProgress("Fetching projects…")
			res, err := c.ProjectFilterWithResponse(cmd.Context(), c.ws, &cmsoapi.ProjectFilterParams{
				Page:    &lf.page,
				PerPage: &lf.perPage,
				Keyword: optional(lf.keyword),
				Sort:    optional(cmsoapi.SortParam(lf.sort)),
				Dir:     optional(cmsoapi.SortDirParam(lf.dir)),
			})
			f.IO.StopProgress()
			what := "workspace " + c.ws
			if err != nil {
				return apiError(err, what)
			}
			if err := checkStatus(res.StatusCode(), res.Body, what); err != nil {
				return err
			}
			if res.JSON200 == nil {
				return unexpectedResponse(what)
			}
			projects := orEmpty(deref(res.JSON200.Projects))

			p, err := f.Printer()
			if err != nil {
				return err
			}
			return p.Print(projects, func() error {
				if len(projects) == 0 {
					f.IO.Info("No projects found")
					return nil
				}
				cs := f.IO.Color()
				t := p.Table("ID", "ALIAS", "NAME", "UPDATED")
				for _, pr := range projects {
					t.Row(pr.Id, pr.Alias, pr.Name, output.Cell{Text: p.Time(pr.UpdatedAt), Style: cs.Dim})
				}
				if err := t.Render(); err != nil {
					return err
				}
				pageHint(f, p.IsHuman(), hasNext(res.JSON200.Page, res.JSON200.PerPage, res.JSON200.TotalCount),
					lf.page, deref(res.JSON200.TotalCount), "projects")
				return nil
			})
		},
	}
	lf.add(cmd)
	return cmd
}

func newCmdProjectCreate(f *core.Factory, o *globalOptions) *cobra.Command {
	var name, alias, description string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a project in a workspace",
		Long: `Create a project in the workspace (-w). --name is required. --alias is the
short name that commands take in place of the ID, unique in the workspace;
the server checks it and reports a taken or invalid alias. Without --alias,
the project has no alias, and -p takes its ID.`,
		Example: `  $ reearth cms project create --name "City parks" --alias city-parks
  $ reearth cms project create -w my-workspace --name "City parks" --json=id,alias`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" {
				return cmdutil.FlagErrorf("--name is required")
			}
			c, err := o.api(cmd.Context(), f, false)
			if err != nil {
				return err
			}
			f.IO.StartProgress("Creating the project…")
			res, err := c.ProjectCreateWithResponse(cmd.Context(), c.ws, &cmsoapi.ProjectCreateParams{}, cmsoapi.ProjectCreateJSONRequestBody{
				Name:        &name,
				Alias:       optional(alias),
				Description: optional(description),
			})
			f.IO.StopProgress()
			what := "workspace " + c.ws
			if err != nil {
				return apiError(err, what)
			}
			if err := checkStatus(res.StatusCode(), res.Body, what); err != nil {
				return err
			}
			// Read the body whatever the 2xx status: the generated parser
			// fills JSON201 only for exactly 201 with a JSON content type,
			// and a created project must not be reported as a failure.
			var pr cmsoapi.Project
			if err := json.Unmarshal(res.Body, &pr); err != nil || pr.Id == "" {
				return unexpectedResponse(what)
			}
			f.IO.Success("Created project %s", pr.Id)
			return printProject(f, &pr)
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&name, "name", "", "Project name (required)")
	fl.StringVar(&alias, "alias", "", "Project alias, unique in the workspace")
	fl.StringVar(&description, "description", "", "Project description")
	return cmd
}

// printProject prints a project: as the API returns it for machines, and
// for people as its details.
func printProject(f *core.Factory, pr *cmsoapi.Project) error {
	p, err := f.Printer()
	if err != nil {
		return err
	}
	return p.Print(pr, func() error {
		return detail(f, p,
			[2]string{"id", pr.Id},
			[2]string{"alias", pr.Alias},
			[2]string{"name", pr.Name},
			[2]string{"description", pr.Description},
			[2]string{"workspace", pr.WorkspaceId},
			[2]string{"created", p.Time(pr.CreatedAt)},
		)
	})
}
