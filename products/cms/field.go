package cms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/reearth/reearth-cms-api/go/cmsoapi"
	"github.com/spf13/cobra"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/core"
)

func newCmdField(f *core.Factory, o *globalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "field",
		Short: "Add, change and delete the fields of models",
		Long: `Add, change and delete the fields of a model of the project (-p). Fields
belong to the model's schema, or to its metadata schema with --metadata. See
a model's fields with ` + "`model schema`" + `. A field is given by its ID or key.

update asks for confirmation unless --yes is passed. delete cannot be
undone, so --yes is not enough: it asks you to type the field as given, or
takes it with --confirm. Both are refused in safe mode (see ` + "`reearth cms --help`" + `).`,
	}
	cmd.AddCommand(newCmdFieldCreate(f, o), newCmdFieldUpdate(f, o), newCmdFieldDelete(f, o))
	return cmd
}

// fieldTypes are the field types the integration API takes, as its
// valueType lists them, except those in unsupportedTypes: the ones the
// CMS web app offers when adding a field.
var fieldTypes = []cmsoapi.ValueType{
	cmsoapi.ValueTypeText, cmsoapi.ValueTypeTextArea, cmsoapi.ValueTypeMarkdown,
	cmsoapi.ValueTypeInteger, cmsoapi.ValueTypeNumber, cmsoapi.ValueTypeBool,
	cmsoapi.ValueTypeDate, cmsoapi.ValueTypeUrl, cmsoapi.ValueTypeAsset, cmsoapi.ValueTypeSelect,
	cmsoapi.ValueTypeGeometry, cmsoapi.ValueTypeGeometryObject, cmsoapi.ValueTypeGeometryEditor,
}

// unsupportedTypes are types the API lists that the CLI does not create,
// with why, as seen on the dev server:
//   - a reference needs the model it points to and a group its fields,
//     which the request has no place for; the server answers with a 500.
//   - the web app does not offer richText. A richText field is created,
//     but the model's page then fails to render.
//   - tag is for metadata fields only (the CMS team), and its tags cannot
//     be set through the API, so a tag field accepts no value.
var unsupportedTypes = map[cmsoapi.ValueType]string{
	cmsoapi.ValueTypeReference: "add it in the CMS",
	cmsoapi.ValueTypeGroup:     "add it in the CMS",
	cmsoapi.ValueTypeRichText:  "the CMS does not offer it; use markdown or textArea",
	cmsoapi.ValueTypeTag:       "its tags cannot be set through the API, so add it in the CMS",
}

// metadataOnlyTypes are types for metadata fields only, as the CMS team
// built them; a model's own fields do not take them.
var metadataOnlyTypes = []cmsoapi.ValueType{cmsoapi.ValueTypeCheckbox}

// deprecatedTypes are types the web app still offers but marks deprecated,
// with what to use instead.
var deprecatedTypes = map[cmsoapi.ValueType]string{
	cmsoapi.ValueTypeGeometryObject: "geometry",
	cmsoapi.ValueTypeGeometryEditor: "geometry",
}

func newCmdFieldCreate(f *core.Factory, o *globalOptions) *cobra.Command {
	var key, typ string
	var required, multiple, metadata bool
	cmd := &cobra.Command{
		Use:   "create <model-id-or-key>",
		Short: "Add a field to a model",
		Long: `Add a field to a model in the project (-p). --key and --type are required.
The key is what items use for the field's value, unique in the model.
--metadata adds it to the model's metadata fields instead.

The API takes only the key, the type, and whether the field is required or
holds several values; the server names the field after its key. Other
settings, such as the options of a select, start empty; set them in the
CMS. reference and group fields need settings the API cannot take, so add
them in the CMS. checkbox is for metadata fields only. tag is for metadata
fields too, but its tags cannot be set through the API, so add it in the
CMS. richText is not offered, as the CMS does not offer it. geometryObject
and geometryEditor are deprecated in the CMS, so prefer geometry.
A date field is reported back as datetime; pass date to create one.

A new model has no metadata schema, and the API cannot add one, so
--metadata fails until a metadata field has been added in the CMS.

Types: ` + strings.Join(fieldTypeNames(), ", ") + `; with --metadata, also
checkbox.`,
		Example: `  $ reearth cms field create parks --key title --type text --required
  $ reearth cms field create parks --key tags --type text --multiple
  $ reearth cms field create parks --key note --type textArea --metadata`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			model := args[0]
			if err := requireArg(model, "model"); err != nil {
				return err
			}
			if key == "" || typ == "" {
				return cmdutil.FlagErrorf("--key and --type are required")
			}
			if err := checkFieldType(typ, metadata); err != nil {
				return err
			}
			c, err := o.api(cmd.Context(), f, true)
			if err != nil {
				return err
			}
			ctx := cmd.Context()

			// Errors from both requests name the model, which is what the
			// user gave; the schema is looked up from it.
			what := "model " + model
			schema, err := modelSchema(ctx, f, c, model, metadata, "")
			if err != nil {
				return err
			}

			warnDeprecatedType(f, typ)
			f.IO.StartProgress("Adding the field…")
			vt := cmsoapi.ValueType(typ)
			res, err := c.FieldCreateWithResponse(ctx, c.ws, c.project, schema, cmsoapi.FieldCreateJSONRequestBody{
				Key:      &key,
				Type:     &vt,
				Required: &required,
				Multiple: &multiple,
			})
			f.IO.StopProgress()
			if err != nil {
				return apiError(err, what)
			}
			if err := checkStatus(res.StatusCode(), res.Body, what); err != nil {
				return err
			}
			var fd cmsoapi.SchemaField
			if err := json.Unmarshal(res.Body, &fd); err != nil || fd.Id == "" {
				return unexpectedResponse(what)
			}
			f.IO.Success("Added field %s to %s", fd.Key, what)
			return printField(f, &fd)
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&key, "key", "", "Field key, unique in the model (required)")
	fl.StringVar(&typ, "type", "", "Field type, such as text, number, bool or date (required)")
	fl.BoolVar(&required, "required", false, "Require a value in every item")
	fl.BoolVar(&multiple, "multiple", false, "Hold several values")
	fl.BoolVar(&metadata, "metadata", false, "Add a metadata field instead")
	return cmd
}

// checkFieldType rejects a --type the API does not take or the CLI does not
// create; metadata says whether the field is a metadata field.
func checkFieldType(typ string, metadata bool) error {
	if why, ok := unsupportedTypes[cmsoapi.ValueType(typ)]; ok {
		return cmdutil.FlagErrorf("a %s field cannot be created here: %s", typ, why)
	}
	if slices.Contains(metadataOnlyTypes, cmsoapi.ValueType(typ)) {
		if !metadata {
			return cmdutil.FlagErrorf("%s is for metadata fields only; pass --metadata", typ)
		}
		return nil
	}
	// Type names are matched exactly, as the API takes them.
	return checkEnum("--type", typ, fieldTypeNames()...)
}

// warnDeprecatedType warns about a type the CMS marks deprecated.
func warnDeprecatedType(f *core.Factory, typ string) {
	if instead, ok := deprecatedTypes[cmsoapi.ValueType(typ)]; ok {
		f.IO.Warn("%s is deprecated in the CMS; prefer %s", typ, instead)
	}
}

func fieldTypeNames() []string {
	names := make([]string, len(fieldTypes))
	for i, t := range fieldTypes {
		names[i] = string(t)
	}
	return names
}

// modelSchema returns the ID of a model's schema, or of its metadata schema
// with metadata: fields belong to a schema, not to the model. field names
// the field that update and delete look for, and is "" for create.
// The OpenAPI doc only calls schemaId "ID of the schema in the model"; that
// a metadataSchemaId works there too was checked on dev, not documented.
func modelSchema(ctx context.Context, f *core.Factory, c *api, model string, metadata bool, field string) (string, error) {
	f.IO.StartProgress("Fetching the model…")
	res, err := c.ModelGetWithResponse(ctx, c.ws, c.project, model)
	f.IO.StopProgress()
	what := "model " + model
	if err != nil {
		return "", apiError(err, what)
	}
	if err := checkStatus(res.StatusCode(), res.Body, what); err != nil {
		return "", err
	}
	if res.JSON200 == nil {
		return "", unexpectedResponse(what)
	}
	schema := deref(res.JSON200.SchemaId)
	if metadata {
		schema = deref(res.JSON200.MetadataSchemaId)
	}
	if schema == "" {
		// A model may have no metadata schema; the API gives no way to add
		// one, so say so rather than guess.
		if metadata && field != "" {
			return "", cmdutil.NotFoundf("field %s not found: %s has no metadata fields", field, what)
		}
		if metadata {
			return "", cmdutil.NewError(cmdutil.ExitError, "cms.no_metadata_schema",
				fmt.Sprintf("%s has no metadata schema", what), "add a metadata field in the CMS first")
		}
		return "", unexpectedResponse(what)
	}
	return schema, nil
}

// printField prints a field as the server returned it.
func printField(f *core.Factory, fd *cmsoapi.SchemaField) error {
	p, err := f.Printer()
	if err != nil {
		return err
	}
	return p.Print(fd, func() error {
		return detail(f, p,
			[2]string{"id", fd.Id},
			[2]string{"key", fd.Key},
			[2]string{"name", fd.Name},
			[2]string{"type", string(fd.Type)},
			[2]string{"required", fmt.Sprint(fd.Required)},
			[2]string{"multiple", fmt.Sprint(fd.Multiple)},
		)
	})
}

// checkFieldStatus is checkStatus for a request on a field. A field that is
// not found may be in the other schema, so the hint points to --metadata.
func checkFieldStatus(code int, body []byte, field, model string, metadata bool) error {
	what := fmt.Sprintf("field %s of model %s", field, model)
	if code == http.StatusNotFound {
		e := cmdutil.NotFoundf("%s not found", what)
		if metadata {
			e.Hint = "if it is not a metadata field, drop --metadata"
		} else {
			e.Hint = "if it is a metadata field, pass --metadata"
		}
		return e
	}
	return checkStatus(code, body, what)
}

func newCmdFieldUpdate(f *core.Factory, o *globalOptions) *cobra.Command {
	var key string
	var required, multiple, metadata bool
	cmd := &cobra.Command{
		Use:     "update <model-id-or-key> <field-id-or-key>",
		Aliases: []string{"edit"},
		Short:   "Change a field's key, required or multiple setting",
		Long: `Change a field of a model. Only the flags that are passed are changed;
--required=false and --multiple=false turn them off. Items keep their
values: with --multiple a value becomes a list of one, and back. Changing
the key changes what items use for the field's value; the values move
with it. --metadata changes a metadata field instead.`,
		Example: `  $ reearth cms field update parks title --required=false --yes
  $ reearth cms field update parks title --key name --yes`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			// There is no --type: what changing the type does to a field's
			// settings and to the values items hold is not known yet.
			model, field := args[0], args[1]
			if err := checkSafeMode(f, "field update"); err != nil {
				return err
			}
			if err := requireArg(model, "model"); err != nil {
				return err
			}
			if err := requireArg(field, "field"); err != nil {
				return err
			}
			fl := cmd.Flags()
			if !fl.Changed("key") && !fl.Changed("required") && !fl.Changed("multiple") {
				return cmdutil.FlagErrorf("pass at least one of --key, --required or --multiple")
			}
			if fl.Changed("key") && key == "" {
				return cmdutil.FlagErrorf("--key cannot be empty")
			}
			c, err := o.api(cmd.Context(), f, true)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			// Find the schema first, so an unknown model is reported before
			// the user is asked to confirm.
			schema, err := modelSchema(ctx, f, c, model, metadata, field)
			if err != nil {
				return err
			}
			if err := f.Confirm(fmt.Sprintf("Update field %s of model %s in project %s?", field, model, c.project)); err != nil {
				return err
			}
			body := cmsoapi.FieldUpdateJSONRequestBody{}
			if fl.Changed("key") {
				body.Key = &key
			}
			if fl.Changed("required") {
				body.Required = &required
			}
			if fl.Changed("multiple") {
				body.Multiple = &multiple
			}
			f.IO.StartProgress("Updating the field…")
			res, err := c.FieldUpdateWithResponse(ctx, c.ws, c.project, schema, field, body)
			f.IO.StopProgress()
			what := "field " + field
			if err != nil {
				return apiError(err, what)
			}
			if err := checkFieldStatus(res.StatusCode(), res.Body, field, model, metadata); err != nil {
				return err
			}
			var fd cmsoapi.SchemaField
			if err := json.Unmarshal(res.Body, &fd); err != nil || fd.Id == "" {
				return unexpectedResponse(what)
			}
			f.IO.Success("Updated field %s of model %s", fd.Key, model)
			if fl.Changed("key") && field != fd.Key && field != fd.Id {
				f.IO.Hint("the old key %s no longer works; items use %s for the field's value", field, fd.Key)
			}
			return printField(f, &fd)
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&key, "key", "", "New field key, unique in the model")
	fl.BoolVar(&required, "required", false, "Require a value in every item (--required=false to stop)")
	fl.BoolVar(&multiple, "multiple", false, "Hold several values (--multiple=false to stop)")
	fl.BoolVar(&metadata, "metadata", false, "Change a metadata field")
	return cmd
}

func newCmdFieldDelete(f *core.Factory, o *globalOptions) *cobra.Command {
	var confirm string
	var metadata bool
	cmd := &cobra.Command{
		Use:   "delete <model-id-or-key> <field-id-or-key>",
		Short: "Delete a field from a model",
		Long: `Delete a field from a model, with the values items hold for it. It cannot
be undone: the CMS has no trash, and a new field with the same key starts
empty. --metadata deletes a metadata field instead.

--yes is not enough. On a terminal, type the field as given to confirm;
elsewhere, pass it again with --confirm.`,
		Example: `  $ reearth cms field delete parks title
  $ reearth cms field delete parks title --confirm title`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			model, field := args[0], args[1]
			if err := checkSafeMode(f, "field delete"); err != nil {
				return err
			}
			if err := requireArg(model, "model"); err != nil {
				return err
			}
			if err := requireArg(field, "field"); err != nil {
				return err
			}
			c, err := o.api(cmd.Context(), f, true)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			// Find the schema first, so an unknown model is reported before
			// the user types the field to confirm.
			schema, err := modelSchema(ctx, f, c, model, metadata, field)
			if err != nil {
				return err
			}
			if err := confirmByName(f, field, confirm,
				fmt.Sprintf("This deletes field %s from model %s in project %s with its values in every item. It cannot be undone.", field, model, c.project)); err != nil {
				return err
			}
			f.IO.StartProgress("Deleting the field…")
			res, err := c.FieldDeleteWithResponse(ctx, c.ws, c.project, schema, field)
			f.IO.StopProgress()
			what := "field " + field
			if err != nil {
				return apiError(err, what)
			}
			if err := checkFieldStatus(res.StatusCode(), res.Body, field, model, metadata); err != nil {
				return err
			}
			return printDeleted(f, "field", res.Body, what)
		},
	}
	cmd.Flags().StringVar(&confirm, "confirm", "", "The field again, to delete without a prompt")
	cmd.Flags().BoolVar(&metadata, "metadata", false, "Delete a metadata field")
	return cmd
}
