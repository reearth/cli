package cms

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	cmsapi "github.com/reearth/reearth-cms-api/go"
	"github.com/reearth/reearth-cms-api/go/cmsoapi"
	"github.com/spf13/cobra"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/core"
	"github.com/reearth/cli/sdk/output"
)

func newCmdModel(f *core.Factory, o *globalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "model",
		Short: "List, show, create, update, delete, copy and import into models, and show their fields",
		Long: `List, show, create, update, delete and copy the models of a project (-p),
import items into them, and show their fields. A model is given by its ID or
its key.

update, and import with --strategy update or upsert, ask for confirmation
unless --yes is passed. delete cannot be undone, so --yes is not enough: it
asks you to type the name, or takes it with --confirm <name>. All three are
refused in safe mode (see ` + "`reearth cms --help`" + `).`,
	}
	cmd.AddCommand(newCmdModelList(f, o), newCmdModelGet(f, o), newCmdModelCreate(f, o),
		newCmdModelUpdate(f, o), newCmdModelDelete(f, o), newCmdModelCopy(f, o),
		newCmdModelImport(f, o), newCmdModelSchema(f, o))
	return cmd
}

func newCmdModelList(f *core.Factory, o *globalOptions) *cobra.Command {
	var page, perPage int
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the models of a project",
		Example: `  $ reearth cms model list -p my-project
  $ reearth cms model list --page 2 --per-page 20
  $ reearth cms model list --json=id,key,name`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkPage(page, perPage); err != nil {
				return err
			}
			project, err := o.requireProject(f)
			if err != nil {
				return err
			}
			c, err := o.client(cmd.Context(), f)
			if err != nil {
				return err
			}
			f.IO.StartProgress("Fetching models…")
			res, err := c.GetModelsPartially(cmd.Context(), project, page, perPage)
			f.IO.StopProgress()
			if err != nil {
				return apiError(err, "project "+project)
			}

			p, err := f.Printer()
			if err != nil {
				return err
			}
			return p.Print(orEmpty(res.Models), func() error {
				if len(res.Models) == 0 {
					f.IO.Info("No models found")
					return nil
				}
				cs := f.IO.Color()
				// No PUBLIC column: the integration API does not return whether a
				// model is public, so cmsapi.Model.Public is always false.
				t := p.Table("ID", "KEY", "NAME", "UPDATED")
				for _, m := range res.Models {
					t.Row(m.ID, m.Key, m.Name, output.Cell{Text: p.Time(m.UpdatedAt), Style: cs.Dim})
				}
				if err := t.Render(); err != nil {
					return err
				}
				pageHint(f, p.IsHuman(), res.HasNext(), page, res.TotalCount, "models")
				return nil
			})
		},
	}
	addPageFlags(cmd, &page, &perPage)
	return cmd
}

func newCmdModelGet(f *core.Factory, o *globalOptions) *cobra.Command {
	return &cobra.Command{
		Use: "get <model-id-or-key>",
		// view and edit are the CLI's verbs; cms keeps get and update.
		Aliases: []string{"view"},
		Short:   "Show a model by ID or key",
		Example: `  $ reearth cms model get 01j...
  $ reearth cms model get parks -p my-project`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := o.client(cmd.Context(), f)
			if err != nil {
				return err
			}
			f.IO.StartProgress("Fetching the model…")
			m, err := c.GetModel(cmd.Context(), args[0])
			f.IO.StopProgress()
			if err != nil {
				return apiError(err, "model "+args[0])
			}
			return printModel(f, m)
		},
	}
}

func newCmdModelCreate(f *core.Factory, o *globalOptions) *cobra.Command {
	var name, key, description string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a model in a project",
		Long: `Create a model in the project (-p). --name and --key are required. The key
is what commands and the API take in place of the model ID, unique in the
project. The new model has no fields; add them with ` + "`field create`" + `.`,
		Example: `  $ reearth cms model create --name Parks --key parks
  $ reearth cms model create -p my-project --name Parks --key parks --json=id,key`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" || key == "" {
				return cmdutil.FlagErrorf("--name and --key are required")
			}
			c, err := o.api(cmd.Context(), f, true)
			if err != nil {
				return err
			}
			f.IO.StartProgress("Creating the model…")
			res, err := c.ModelCreateWithResponse(cmd.Context(), c.ws, c.project, &cmsoapi.ModelCreateParams{}, cmsoapi.ModelCreateJSONRequestBody{
				Name:        &name,
				Key:         &key,
				Description: optional(description),
			})
			f.IO.StopProgress()
			what := "project " + c.project
			if err != nil {
				return apiError(err, what)
			}
			if err := checkStatus(res.StatusCode(), res.Body, what); err != nil {
				return err
			}
			// Read it as model get does, so both print the same fields. That
			// type has no description or schema; adding them later to both
			// commands is compatible, while printing them here only is not.
			var m cmsapi.Model
			if err := json.Unmarshal(res.Body, &m); err != nil || m.ID == "" {
				return unexpectedResponse(what)
			}
			f.IO.Success("Created model %s", m.ID)
			return printModel(f, &m)
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&name, "name", "", "Model name (required)")
	fl.StringVar(&key, "key", "", "Model key, unique in the project (required)")
	fl.StringVar(&description, "description", "", "Model description")
	return cmd
}

func newCmdModelUpdate(f *core.Factory, o *globalOptions) *cobra.Command {
	var name, key, description string
	cmd := &cobra.Command{
		Use: "update <model-id-or-key>",
		// view and edit are the CLI's verbs; cms keeps get and update.
		Aliases: []string{"edit"},
		Short:   "Change a model's name, key or description",
		Long: `Change a model's name, key or description. Only the flags that are passed
are changed; pass --description with an empty value to clear it. Changing
the key changes what commands and the API take for the model.`,
		Example: `  $ reearth cms model update parks --name "City parks" --yes
  $ reearth cms model update parks --key city-parks --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			model := args[0]
			if err := checkSafeMode(f, "model update"); err != nil {
				return err
			}
			if err := requireArg(model, "model"); err != nil {
				return err
			}
			fl := cmd.Flags()
			if !fl.Changed("name") && !fl.Changed("key") && !fl.Changed("description") {
				return cmdutil.FlagErrorf("pass at least one of --name, --key or --description")
			}
			if (fl.Changed("name") && name == "") || (fl.Changed("key") && key == "") {
				return cmdutil.FlagErrorf("--name and --key cannot be empty")
			}
			c, err := o.api(cmd.Context(), f, true)
			if err != nil {
				return err
			}
			if err := f.Confirm(fmt.Sprintf("Update model %s in project %s?", model, c.project)); err != nil {
				return err
			}
			body := cmsoapi.ModelUpdateJSONRequestBody{}
			if fl.Changed("name") {
				body.Name = &name
			}
			if fl.Changed("key") {
				body.Key = &key
			}
			if fl.Changed("description") {
				body.Description = &description
			}
			f.IO.StartProgress("Updating the model…")
			res, err := c.ModelUpdateWithResponse(cmd.Context(), c.ws, c.project, model, body)
			f.IO.StopProgress()
			what := "model " + model
			if err != nil {
				return apiError(err, what)
			}
			if err := checkStatus(res.StatusCode(), res.Body, what); err != nil {
				return err
			}
			// Read as model get and model create do, so all three print the
			// same fields. That type has no description, so a changed one is
			// not shown; adding it is left to all three at once.
			var m cmsapi.Model
			if err := json.Unmarshal(res.Body, &m); err != nil || m.ID == "" {
				return unexpectedResponse(what)
			}
			f.IO.Success("Updated model %s", m.ID)
			if fl.Changed("key") && model != m.Key && model != m.ID {
				f.IO.Hint("the old key %s no longer works; use %s", model, m.Key)
			}
			return printModel(f, &m)
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&name, "name", "", "New model name")
	fl.StringVar(&key, "key", "", "New model key, unique in the project")
	fl.StringVar(&description, "description", "", "New model description")
	return cmd
}

func newCmdModelDelete(f *core.Factory, o *globalOptions) *cobra.Command {
	var confirm string
	cmd := &cobra.Command{
		Use:   "delete <model-id-or-key>",
		Short: "Delete a model and its items",
		Long: `Delete a model with its fields and items. It cannot be undone: the CMS has
no trash.

--yes is not enough. On a terminal, type the model as given to confirm;
elsewhere, pass it again with --confirm.`,
		Example: `  $ reearth cms model delete parks -p my-project
  $ reearth cms model delete parks -p my-project --confirm parks`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			model := args[0]
			if err := checkSafeMode(f, "model delete"); err != nil {
				return err
			}
			if err := requireArg(model, "model"); err != nil {
				return err
			}
			c, err := o.api(cmd.Context(), f, true)
			if err != nil {
				return err
			}
			// The project may come from -p or its defaults, as for every model
			// command; the prompt and the refusal without --confirm name it.
			if err := confirmByName(f, model, confirm,
				fmt.Sprintf("This deletes model %s in project %s with its items. It cannot be undone.", model, c.project)); err != nil {
				return err
			}
			f.IO.StartProgress("Deleting the model…")
			res, err := c.ModelDeleteWithResponse(cmd.Context(), c.ws, c.project, model)
			f.IO.StopProgress()
			what := "model " + model
			if err != nil {
				return apiError(err, what)
			}
			if err := checkStatus(res.StatusCode(), res.Body, what); err != nil {
				return err
			}
			return printDeleted(f, "model", res.Body, what)
		},
	}
	cmd.Flags().StringVar(&confirm, "confirm", "", "The model again, to delete without a prompt")
	return cmd
}

// newCmdModelCopy copies a model. The API reference says the schema and the
// items are copied; on dev (2026-12) only the schema was, which the CMS team
// treats as a bug. The help leaves items out until the server is fixed.
func newCmdModelCopy(f *core.Factory, o *globalOptions) *cobra.Command {
	var name, key string
	cmd := &cobra.Command{
		Use:   "copy <model-id-or-key>",
		Short: "Copy a model to a new model in the same project",
		Long: `Copy a model to a new model in the same project, with the name and key
given by --name and --key.`,
		Example: `  $ reearth cms model copy parks --name "Parks (copy)" --key parks-copy
  $ reearth cms model copy parks -p my-project --name "Parks 2" --key parks-2 --json=id,key`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			model := args[0]
			if err := requireArg(model, "model"); err != nil {
				return err
			}
			if name == "" || key == "" {
				return cmdutil.FlagErrorf("--name and --key are required")
			}
			c, err := o.api(cmd.Context(), f, true)
			if err != nil {
				return err
			}
			f.IO.StartProgress("Copying the model…")
			res, err := c.ModelCopyWithResponse(cmd.Context(), c.ws, c.project, model, cmsoapi.ModelCopyJSONRequestBody{
				Name: &name,
				Key:  &key,
			})
			f.IO.StopProgress()
			what := "model " + model
			if err != nil {
				return apiError(err, what)
			}
			if err := checkStatus(res.StatusCode(), res.Body, what); err != nil {
				return err
			}
			// Read as model get does, so both print the same fields.
			var m cmsapi.Model
			if err := json.Unmarshal(res.Body, &m); err != nil || m.ID == "" {
				return unexpectedResponse(what)
			}
			f.IO.Success("Copied model %s to %s", model, m.ID)
			return printModel(f, &m)
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&name, "name", "", "Name of the new model (required)")
	fl.StringVar(&key, "key", "", "Key of the new model, unique in the project (required)")
	return cmd
}

// printModel prints a model: as the API returns it for machines, and for
// people as its details.
func printModel(f *core.Factory, m *cmsapi.Model) error {
	p, err := f.Printer()
	if err != nil {
		return err
	}
	return p.Print(m, func() error {
		return detail(f, p,
			[2]string{"id", m.ID},
			[2]string{"key", m.Key},
			[2]string{"name", m.Name},
			[2]string{"project", m.ProjectID},
			[2]string{"schema", m.SchemaID},
			[2]string{"metadata schema", m.MetadataSchemaID},
			[2]string{"updated", p.Time(m.UpdatedAt)},
		)
	})
}

func newCmdModelSchema(f *core.Factory, o *globalOptions) *cobra.Command {
	var metadata bool
	cmd := &cobra.Command{
		Use:   "schema <model-id-or-key>",
		Short: "Show the fields of a model as a JSON Schema",
		Long: `Show the fields of a model: their keys, types, and whether they are
required, as the JSON Schema the API returns. Use the keys and types with
` + "`item create`" + ` and ` + "`item update`" + ` (-k, -t). --metadata shows the metadata
fields instead (-K, -T).`,
		Example: `  $ reearth cms model schema parks -p my-project
  $ reearth cms model schema parks --metadata
  $ reearth cms model schema parks --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			model := args[0]
			c, err := o.api(cmd.Context(), f, true)
			if err != nil {
				return err
			}
			f.IO.StartProgress("Fetching the schema…")
			var (
				code int
				body []byte
				doc  *cmsoapi.JSONSchema
			)
			if metadata {
				res, rerr := c.MetadataSchemaByModelAsJSONWithResponse(cmd.Context(), c.ws, c.project, model)
				if err = rerr; err == nil {
					code, body, doc = res.StatusCode(), res.Body, res.JSON200
				}
			} else {
				res, rerr := c.SchemaByModelAsJSONWithResponse(cmd.Context(), c.ws, c.project, model)
				if err = rerr; err == nil {
					code, body, doc = res.StatusCode(), res.Body, res.JSON200
				}
			}
			f.IO.StopProgress()
			what := "model " + model
			if err != nil {
				return apiError(err, what)
			}
			if err := checkStatus(code, body, what); err != nil {
				return err
			}
			var s jsonSchema
			if doc == nil || json.Unmarshal(body, &s) != nil {
				return unexpectedResponse(what)
			}

			p, err := f.Printer()
			if err != nil {
				return err
			}
			return p.Print(*doc, func() error {
				rows := s.rows("")
				if len(rows) == 0 {
					f.IO.Info("No fields")
					return nil
				}
				cs := f.IO.Color()
				t := p.Table("KEY", "TYPE", "REQUIRED", "MULTIPLE", "TITLE", "OPTIONS")
				for _, r := range rows {
					t.Row(r.key, r.typ, r.required, r.multiple, output.Cell{Text: r.title, Style: cs.Dim}, r.options)
				}
				return t.Render()
			})
		},
	}
	cmd.Flags().BoolVar(&metadata, "metadata", false, "Show the metadata fields")
	return cmd
}

// jsonSchema is the part of a model's JSON Schema that describes its fields.
// Each property is a field; x- keywords carry the CMS field type.
type jsonSchema struct {
	Title      string                `json:"title"`
	Type       string                `json:"type"`
	FieldType  string                `json:"x-fieldType"`
	Required   bool                  `json:"x-required"`
	Multiple   bool                  `json:"x-multiple"`
	Options    []string              `json:"x-options"`
	Properties map[string]jsonSchema `json:"properties"`
	Items      *jsonSchema           `json:"items"`
}

type schemaRow struct {
	key, typ, title, options string
	required, multiple       bool
}

// rows lists the fields by key, as the schema gives them, with the fields of
// a group under the group's key, as group.field.
func (s jsonSchema) rows(prefix string) []schemaRow {
	var rows []schemaRow
	for _, key := range slices.Sorted(maps.Keys(s.Properties)) {
		fd := s.Properties[key]
		name := prefix + key
		rows = append(rows, schemaRow{key: name, typ: fd.FieldType, title: fd.Title,
			options: strings.Join(fd.Options, ", "), required: fd.Required, multiple: fd.Multiple})
		if fd.FieldType != "group" {
			continue
		}
		// A multiple group gives its fields under items.
		group := fd
		if fd.Items != nil && len(fd.Properties) == 0 {
			group = *fd.Items
		}
		rows = append(rows, group.rows(name+".")...)
	}
	return rows
}

func addPageFlags(cmd *cobra.Command, page, perPage *int) {
	cmd.Flags().IntVar(page, "page", 1, "Page number")
	cmd.Flags().IntVar(perPage, "per-page", 50, "Results per page")
}

// maxPerPage is the most results the API returns in a page.
const maxPerPage = 100

func checkPage(page, perPage int) error {
	if page < 1 || perPage < 1 {
		return cmdutil.FlagErrorf("--page and --per-page must be 1 or more")
	}
	if perPage > maxPerPage {
		return cmdutil.FlagErrorf("--per-page must be %d or less", maxPerPage)
	}
	return nil
}

// listFlags are the paging, search and order flags of a list command.
type listFlags struct {
	page, perPage      int
	keyword, sort, dir string
}

func (l *listFlags) add(cmd *cobra.Command) {
	addPageFlags(cmd, &l.page, &l.perPage)
	cmd.Flags().StringVar(&l.keyword, "keyword", "", "Only show results that match a keyword")
	cmd.Flags().StringVar(&l.sort, "sort", "", "Sort by createdAt or updatedAt")
	cmd.Flags().StringVar(&l.dir, "dir", "", "Sort direction with --sort: asc or desc")
}

func (l *listFlags) check() error {
	if err := checkPage(l.page, l.perPage); err != nil {
		return err
	}
	if err := checkEnum("--sort", l.sort, "createdAt", "updatedAt"); err != nil {
		return err
	}
	if l.dir != "" && l.sort == "" {
		return cmdutil.FlagErrorf("--dir needs --sort")
	}
	return checkEnum("--dir", l.dir, "asc", "desc")
}

// checkEnum accepts "" or one of values for flag.
func checkEnum(flag, v string, values ...string) error {
	if v == "" || slices.Contains(values, v) {
		return nil
	}
	return cmdutil.FlagErrorf("%s must be %s, not %q", flag, strings.Join(values, " or "), v)
}

// optional returns a pointer to v, or nil for the zero value, for the
// optional parameters of the generated client.
func optional[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}

// hasNext reports whether a page of the generated client's results is
// followed by another.
func hasNext(page, perPage, total *int) bool {
	if page == nil || perPage == nil || total == nil || *perPage == 0 {
		return false
	}
	return *total > *page**perPage
}

// deref returns what p points at, or the zero value for nil.
func deref[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}

// orEmpty returns s, or an empty slice for nil, so that --json prints []
// rather than null when the API leaves a list out.
func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// pageHint tells a person when there are more pages. total is the number of
// results in all, as the API reports it.
func pageHint(f *core.Factory, human, hasNext bool, page, total int, what string) {
	if human && hasNext {
		f.IO.Hint("page %d (%d %s in all); pass --page %d for the next", page, total, what, page+1)
	}
}
