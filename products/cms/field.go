package cms

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/reearth/reearth-cms-api/go/cmsoapi"
	"github.com/spf13/cobra"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/core"
)

func newCmdField(f *core.Factory, o *globalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "field",
		Short: "Add fields to models",
		Long: `Add fields to a model of the project (-p). Fields belong to the model's
schema, or to its metadata schema with --metadata. See a model's fields with
` + "`model schema`" + `.`,
	}
	cmd.AddCommand(newCmdFieldCreate(f, o))
	return cmd
}

// fieldTypes are the field types the integration API takes, as its
// valueType lists them, except those in unsupportedTypes.
var fieldTypes = []cmsoapi.ValueType{
	cmsoapi.ValueTypeText, cmsoapi.ValueTypeTextArea, cmsoapi.ValueTypeMarkdown,
	cmsoapi.ValueTypeInteger, cmsoapi.ValueTypeNumber, cmsoapi.ValueTypeBool, cmsoapi.ValueTypeCheckbox,
	cmsoapi.ValueTypeDate, cmsoapi.ValueTypeUrl, cmsoapi.ValueTypeAsset, cmsoapi.ValueTypeSelect,
	cmsoapi.ValueTypeTag, cmsoapi.ValueTypeGeometry, cmsoapi.ValueTypeGeometryObject, cmsoapi.ValueTypeGeometryEditor,
}

// unsupportedTypes are types the API lists that the CLI does not create,
// with why, as seen on the dev server:
//   - a reference needs the model it points to and a group its fields,
//     which the request has no place for; the server answers with a 500.
//   - a richText field is created, but the CMS web app cannot show it and
//     the model's page fails to render.
var unsupportedTypes = map[cmsoapi.ValueType]string{
	cmsoapi.ValueTypeReference: "add it in the CMS",
	cmsoapi.ValueTypeGroup:     "add it in the CMS",
	cmsoapi.ValueTypeRichText:  "the CMS cannot show it; use markdown or textArea",
}

func newCmdFieldCreate(f *core.Factory, o *globalOptions) *cobra.Command {
	var key, typ string
	var required, multiple, metadata bool
	types := make([]string, len(fieldTypes))
	for i, t := range fieldTypes {
		types[i] = string(t)
	}
	cmd := &cobra.Command{
		Use:   "create <model-id-or-key>",
		Short: "Add a field to a model",
		Long: `Add a field to a model in the project (-p). --key and --type are required.
The key is what items use for the field's value, unique in the model.
--metadata adds it to the model's metadata fields instead.

The API takes only the key, the type, and whether the field is required or
holds several values; the server names the field after its key. Other
settings, such as the options of a select or a tag, start empty; set them
in the CMS. reference and group fields need settings the API cannot take,
so add them in the CMS. richText is not offered: the CMS cannot show it.
A date field is reported back as datetime; pass date to create one.

A new model has no metadata schema, and the API cannot add one, so
--metadata fails until a metadata field has been added in the CMS.

Types: ` + strings.Join(types, ", ") + `.`,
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
			if why, ok := unsupportedTypes[cmsoapi.ValueType(typ)]; ok {
				return cmdutil.FlagErrorf("a %s field cannot be created here: %s", typ, why)
			}
			// Type names are matched exactly, as the API takes them.
			if err := checkEnum("--type", typ, types...); err != nil {
				return err
			}
			c, err := o.api(cmd.Context(), f, true)
			if err != nil {
				return err
			}
			ctx := cmd.Context()

			// Fields belong to a schema, not to the model, so find the
			// model's schema first.
			f.IO.StartProgress("Fetching the model…")
			mres, err := c.ModelGetWithResponse(ctx, c.ws, c.project, model)
			f.IO.StopProgress()
			// Errors from both requests name the model, which is what the
			// user gave; the schema is looked up from it.
			what := "model " + model
			if err != nil {
				return apiError(err, what)
			}
			if err := checkStatus(mres.StatusCode(), mres.Body, what); err != nil {
				return err
			}
			if mres.JSON200 == nil {
				return unexpectedResponse(what)
			}
			schema := deref(mres.JSON200.SchemaId)
			if metadata {
				schema = deref(mres.JSON200.MetadataSchemaId)
			}
			if schema == "" {
				// A model may have no metadata schema; the API gives no
				// way to add one, so say so rather than guess.
				if metadata {
					return cmdutil.NewError(cmdutil.ExitError, "cms.no_metadata_schema",
						fmt.Sprintf("%s has no metadata schema", what), "add a metadata field in the CMS first")
				}
				return unexpectedResponse(what)
			}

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
