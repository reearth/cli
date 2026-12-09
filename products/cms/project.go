package cms

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/reearth/reearth-cms-api/go/cmsoapi"
	"github.com/spf13/cobra"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/core"
	"github.com/reearth/cli/sdk/output"
)

func newCmdProject(f *core.Factory, o *globalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "project",
		Short: "List, show, create, update and delete projects",
		Long: `List the projects of a workspace (-w), to find the project to pass to -p,
and show, create, update and delete them. A project is given by its ID or
its alias; get, update and delete take it as an argument or from -p.

update asks for confirmation unless --yes is passed. delete cannot be
undone, so --yes is not enough: it asks you to type the name, or takes it
with --confirm <name>. Both are refused in safe mode (see ` + "`reearth cms --help`" + `).`,
	}
	cmd.AddCommand(newCmdProjectList(f, o), newCmdProjectGet(f, o), newCmdProjectCreate(f, o),
		newCmdProjectUpdate(f, o), newCmdProjectDelete(f, o))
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

// projectArg returns the project from the argument, or else from -p,
// REEARTH_CMS_PROJECT or .reearth.yaml. An argument wins over -p, as it
// does for the other commands that take one.
func (o *globalOptions) projectArg(f *core.Factory, args []string) (string, error) {
	if len(args) == 1 {
		return args[0], requireArg(args[0], "project")
	}
	return o.requireProject(f)
}

// requireArg rejects an empty argument, which would otherwise make a path
// such as /projects/ that names no project.
func requireArg(v, what string) error {
	if v == "" {
		return cmdutil.FlagErrorf("the %s cannot be empty", what)
	}
	return nil
}

func newCmdProjectGet(f *core.Factory, o *globalOptions) *cobra.Command {
	return &cobra.Command{
		Use: "get [project]",
		// view and edit are the CLI's verbs; cms keeps get and update.
		Aliases: []string{"view"},
		Short:   "Show a project by ID or alias",
		Example: `  $ reearth cms project get city-parks -w my-workspace
  $ reearth cms project get -p city-parks --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, err := o.projectArg(f, args)
			if err != nil {
				return err
			}
			c, err := o.api(cmd.Context(), f, false)
			if err != nil {
				return err
			}
			f.IO.StartProgress("Fetching the project…")
			res, err := c.ProjectGetWithResponse(cmd.Context(), c.ws, project)
			f.IO.StopProgress()
			what := "project " + project
			if err != nil {
				return apiError(err, what)
			}
			if err := checkStatus(res.StatusCode(), res.Body, what); err != nil {
				return err
			}
			var pr cmsoapi.Project
			if err := json.Unmarshal(res.Body, &pr); err != nil || pr.Id == "" {
				return unexpectedResponse(what)
			}
			return printProject(f, &pr)
		},
	}
}

func newCmdProjectUpdate(f *core.Factory, o *globalOptions) *cobra.Command {
	var name, alias, description string
	cmd := &cobra.Command{
		Use:     "update [project]",
		Aliases: []string{"edit"},
		Short:   "Change a project's name, alias or description",
		Long: `Change a project's name, alias or description. Only the flags that are
passed are changed; --description "" clears the description. Changing the
alias changes what -p and the API paths take for the project.`,
		Example: `  $ reearth cms project update city-parks --name "City parks 2026" --yes
  $ reearth cms project update city-parks --description "" --yes`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkSafeMode(f, "project update"); err != nil {
				return err
			}
			fl := cmd.Flags()
			if !fl.Changed("name") && !fl.Changed("alias") && !fl.Changed("description") {
				return cmdutil.FlagErrorf("pass at least one of --name, --alias or --description")
			}
			if fl.Changed("name") && name == "" {
				return cmdutil.FlagErrorf("--name cannot be empty")
			}
			project, err := o.projectArg(f, args)
			if err != nil {
				return err
			}
			c, err := o.api(cmd.Context(), f, false)
			if err != nil {
				return err
			}
			if err := f.Confirm(fmt.Sprintf("Update project %s in workspace %s?", project, c.ws)); err != nil {
				return err
			}
			// --alias "" is sent as is: whether the server clears the alias
			// or refuses it is its call, and its message is shown.
			body := cmsoapi.ProjectUpdateJSONRequestBody{}
			if fl.Changed("name") {
				body.Name = &name
			}
			if fl.Changed("alias") {
				body.Alias = &alias
			}
			if fl.Changed("description") {
				body.Description = &description
			}
			f.IO.StartProgress("Updating the project…")
			res, err := c.ProjectUpdateWithResponse(cmd.Context(), c.ws, project, body)
			f.IO.StopProgress()
			what := "project " + project
			if err != nil {
				return apiError(err, what)
			}
			if err := checkStatus(res.StatusCode(), res.Body, what); err != nil {
				return err
			}
			var pr cmsoapi.Project
			if err := json.Unmarshal(res.Body, &pr); err != nil || pr.Id == "" {
				return unexpectedResponse(what)
			}
			f.IO.Success("Updated project %s", pr.Id)
			if fl.Changed("alias") && project != pr.Alias && project != pr.Id {
				f.IO.Hint("the old alias %s no longer works; update -p, REEARTH_CMS_PROJECT or cms.project where it is used", project)
			}
			return printProject(f, &pr)
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&name, "name", "", "New project name")
	fl.StringVar(&alias, "alias", "", "New project alias, unique in the workspace")
	fl.StringVar(&description, "description", "", "New project description")
	return cmd
}

func newCmdProjectDelete(f *core.Factory, o *globalOptions) *cobra.Command {
	var confirm string
	cmd := &cobra.Command{
		Use:   "delete <project>",
		Short: "Delete a project that has no models",
		Long: `Delete a project with its assets. It cannot be undone: unlike Visualizer,
the CMS has no trash. The server refuses a project that still has models,
so delete them first with ` + "`model delete`" + `. The project is taken only as an argument, not
from -p, so that a default project is never deleted by accident.

--yes is not enough. On a terminal, type the project as given to confirm;
elsewhere, pass it again with --confirm.`,
		Example: `  $ reearth cms project delete city-parks -w my-workspace
  $ reearth cms project delete city-parks -w my-workspace --confirm city-parks`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			project := args[0]
			if err := checkSafeMode(f, "project delete"); err != nil {
				return err
			}
			if err := requireArg(project, "project"); err != nil {
				return err
			}
			c, err := o.api(cmd.Context(), f, false)
			if err != nil {
				return err
			}
			if err := confirmByName(f, project, confirm,
				fmt.Sprintf("This deletes project %s in workspace %s with its assets. It cannot be undone.", project, c.ws)); err != nil {
				return err
			}
			f.IO.StartProgress("Deleting the project…")
			// A project that still has models is refused with a 400; the
			// server's message says so and is shown as is.
			res, err := c.ProjectDeleteWithResponse(cmd.Context(), c.ws, project)
			f.IO.StopProgress()
			what := "project " + project
			if err != nil {
				return apiError(err, what)
			}
			if err := checkStatus(res.StatusCode(), res.Body, what); err != nil {
				return err
			}
			return printDeleted(f, "project", res.Body, what)
		},
	}
	cmd.Flags().StringVar(&confirm, "confirm", "", "The project again, to delete without a prompt")
	return cmd
}

// confirmByName confirms a delete that cannot be undone. --yes is not
// enough, since it is easily passed out of habit: the user types the name
// on a terminal, or passes it again with --confirm.
func confirmByName(f *core.Factory, name, confirm, warning string) error {
	if confirm != "" {
		if confirm != name {
			return cmdutil.FlagErrorf("--confirm %q does not match %q", confirm, name)
		}
		return nil
	}
	if !f.IO.CanPrompt() {
		return cmdutil.NewError(cmdutil.ExitUsage, "confirmation_required",
			"confirmation required: "+warning,
			fmt.Sprintf("--yes is not enough for a delete; pass --confirm %s", name))
	}
	f.IO.Warn("%s", warning)
	got, err := f.Prompter.Input(fmt.Sprintf("Type %s to confirm", name), "")
	if err != nil {
		return err
	}
	if strings.TrimSpace(got) != name {
		return cmdutil.ErrCancel
	}
	return nil
}

// printDeleted prints what a delete request returned: the ID of what was
// deleted, as the server gives it. The API documents a 200 with the ID, so a
// body without one is reported rather than filled in from the argument,
// which may be an alias or key rather than the ID.
func printDeleted(f *core.Factory, kind string, body []byte, what string) error {
	var d struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &d); err != nil || d.ID == "" {
		return unexpectedResponse(what)
	}
	p, err := f.Printer()
	if err != nil {
		return err
	}
	return p.Print(struct {
		ID      string `json:"id"`
		Deleted bool   `json:"deleted"`
	}{d.ID, true}, func() error {
		f.IO.Success("Deleted %s %s", kind, d.ID)
		return nil
	})
}
