package cms

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/reearth/reearth-cms-api/go/cmsoapi"
	"github.com/spf13/cobra"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/core"
)

// importResult is the body of a model import response.
type importResult struct {
	ModelID       *string                `json:"modelId,omitempty"`
	ItemsCount    *int                   `json:"itemsCount,omitempty"`
	InsertedCount *int                   `json:"insertedCount,omitempty"`
	UpdatedCount  *int                   `json:"updatedCount,omitempty"`
	IgnoredCount  *int                   `json:"ignoredCount,omitempty"`
	NewFields     *[]cmsoapi.SchemaField `json:"newFields,omitempty"`
}

func newCmdModelImport(f *core.Factory, o *globalOptions) *cobra.Command {
	var (
		file, asset, format, strategy, geometryField string
		mutateSchema                                 bool
	)
	cmd := &cobra.Command{
		Use:   "import <model-id-or-key>",
		Short: "Import items into a model from a JSON or GeoJSON file",
		Long: `Import items into a model from a JSON or GeoJSON file: a local file (-f), or
an asset already uploaded (--asset).

--strategy says what to do with the items: insert adds them, update changes
existing ones, and upsert does both. update and upsert ask for confirmation
unless --yes is passed, and are refused in safe mode. --mutate-schema lets
the import add fields the model does not have. For GeoJSON, --geometry-field
names the field that takes each feature's geometry.`,
		Example: `  $ reearth cms model import parks -f ./parks.json --format json --strategy insert
  $ reearth cms model import parks -f ./parks.geojson --format geojson --strategy insert --geometry-field location
  $ reearth cms model import parks --asset 01j... --format json --strategy upsert --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			model := args[0]
			if err := requireArg(model, "model"); err != nil {
				return err
			}
			if (file == "") == (asset == "") {
				return cmdutil.FlagErrorf("pass either -f or --asset")
			}
			if format == "" || strategy == "" {
				return cmdutil.FlagErrorf("--format and --strategy are required")
			}
			if err := checkEnum("--format", format, "json", "geojson"); err != nil {
				return err
			}
			if err := checkEnum("--strategy", strategy, "insert", "update", "upsert"); err != nil {
				return err
			}
			changes := strategy != "insert"
			if changes {
				if err := checkSafeMode(f, "model import --strategy "+strategy); err != nil {
					return err
				}
			}
			// The API takes the format as geoJson.
			apiFormat := format
			if format == "geojson" {
				apiFormat = "geoJson"
			}
			// Open -f before the confirm prompt, so a wrong path fails first.
			var fh *os.File
			if file != "" {
				var err error
				if fh, err = openImportFile(file); err != nil {
					return err
				}
				defer func() { _ = fh.Close() }()
			}
			// The server imports before it answers, which for a large file or
			// asset takes longer than the API client's overall timeout.
			c, err := o.apiWith(cmd.Context(), f, true, withoutTimeout)
			if err != nil {
				return err
			}
			if changes {
				if err := f.Confirm(fmt.Sprintf("Import into model %s in project %s, changing existing items (--strategy %s)?", model, c.project, strategy)); err != nil {
					return err
				}
			}
			what := "model " + model
			var code int
			var body []byte
			if fh != nil {
				f.IO.StartProgress("Importing the items…")
				ctype, r := importForm(fh, filepath.Base(file), apiFormat, strategy, geometryField, mutateSchema)
				res, rerr := c.ModelImportWithBodyWithResponse(cmd.Context(), c.ws, c.project, model, ctype, r, noRetry)
				if err = rerr; err == nil {
					code, body = res.StatusCode(), res.Body
				}
			} else {
				f.IO.StartProgress("Importing the items…")
				res, rerr := c.ModelImportWithResponse(cmd.Context(), c.ws, c.project, model, cmsoapi.ModelImportJSONRequestBody{
					AssetId:          asset,
					Format:           cmsoapi.ModelImportJSONBodyFormat(apiFormat),
					Strategy:         cmsoapi.ModelImportJSONBodyStrategy(strategy),
					MutateSchema:     &mutateSchema,
					GeometryFieldKey: optional(geometryField),
				}, noRetry)
				if err = rerr; err == nil {
					code, body = res.StatusCode(), res.Body
				}
			}
			f.IO.StopProgress()
			if err == nil {
				err = checkStatus(code, body, what)
			} else {
				err = apiError(err, what)
			}
			if err != nil {
				return importMayHaveRun(err, model)
			}
			var ir importResult
			if err := json.Unmarshal(body, &ir); err != nil {
				return unexpectedResponse(what)
			}
			f.IO.Success("Imported into model %s", model)
			return printImport(f, &ir)
		},
	}
	fl := cmd.Flags()
	fl.StringVarP(&file, "file", "f", "", "JSON or GeoJSON file to import")
	// item list has a different --asset (embed asset data); the API's own name,
	// assetId, is kept here rather than a new name like --from-asset.
	fl.StringVar(&asset, "asset", "", "ID of an asset to import")
	fl.StringVar(&format, "format", "", "File format: json or geojson (required)")
	fl.StringVar(&strategy, "strategy", "", "What to do with the items: insert, update or upsert (required)")
	// Adding fields is allowed in safe mode, as field create is: it changes no
	// existing data.
	fl.BoolVar(&mutateSchema, "mutate-schema", false, "Add fields the model does not have")
	// --geometry-field is passed on with --format json too: what the server
	// does with it there is its call, not the CLI's.
	fl.StringVar(&geometryField, "geometry-field", "", "Key of the field for each feature's geometry (GeoJSON)")
	return cmd
}

// noRetry keeps the HTTP client from sending an import again after a 5xx or
// a network error: the server may have imported already, and with --strategy
// insert a second import adds the items twice. The client resends only a body
// it can rebuild, so this drops GetBody. It also drops the resend after a 401
// with a refreshed token; that import fails with exit 4 and can be run again.
func noRetry(_ context.Context, req *http.Request) error {
	req.GetBody = nil
	return nil
}

// importForm streams a multipart form with the file and the import's
// options, and returns its content type.
func importForm(file io.Reader, name, format, strategy, geometryField string, mutateSchema bool) (string, io.Reader) {
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		err := func() error {
			for _, kv := range [][2]string{
				{"format", format},
				{"strategy", strategy},
				{"mutateSchema", strconv.FormatBool(mutateSchema)},
				{"geometryFieldKey", geometryField},
			} {
				if kv[1] == "" {
					continue
				}
				if err := mw.WriteField(kv[0], kv[1]); err != nil {
					return err
				}
			}
			w, err := mw.CreateFormFile("file", name)
			if err != nil {
				return err
			}
			if _, err := io.Copy(w, file); err != nil {
				return err
			}
			return mw.Close()
		}()
		pw.CloseWithError(err)
	}()
	return mw.FormDataContentType(), pr
}

// printImport prints an import's result: as the API returns it for
// machines, and for people as its counts and new fields.
func printImport(f *core.Factory, ir *importResult) error {
	p, err := f.Printer()
	if err != nil {
		return err
	}
	count := func(n *int) string {
		if n == nil {
			return ""
		}
		return strconv.Itoa(*n)
	}
	return p.Print(ir, func() error {
		var fields bytes.Buffer
		for i, fd := range deref(ir.NewFields) {
			if i > 0 {
				fields.WriteString(", ")
			}
			fmt.Fprintf(&fields, "%s (%s)", fd.Key, fd.Type)
		}
		return detail(f, p,
			[2]string{"model", deref(ir.ModelID)},
			[2]string{"items", count(ir.ItemsCount)},
			[2]string{"inserted", count(ir.InsertedCount)},
			[2]string{"updated", count(ir.UpdatedCount)},
			[2]string{"ignored", count(ir.IgnoredCount)},
			[2]string{"new fields", fields.String()},
		)
	})
}

// openImportFile opens the file given to -f. A directory opens without an
// error but fails only once the upload reads it, so it is refused here.
func openImportFile(path string) (*os.File, error) {
	unreadable := func(err error) error {
		return &cmdutil.Error{Exit: cmdutil.ExitUsage, Code: "cms.file_unreadable", Err: err,
			Message: err.Error(), Hint: "check the path given to -f"}
	}
	fh, err := os.Open(path)
	if err != nil {
		return nil, unreadable(err)
	}
	st, err := fh.Stat()
	if err == nil && st.IsDir() {
		err = fmt.Errorf("%s is a directory", path)
	}
	if err != nil {
		_ = fh.Close()
		return nil, unreadable(err)
	}
	return fh, nil
}

// importMayHaveRun adds a hint to an import that failed without a clear
// answer (a network error or a 5xx): the server may have imported before
// the connection broke, and running --strategy insert again duplicates items.
func importMayHaveRun(err error, model string) error {
	var ce *cmdutil.Error
	if errors.As(err, &ce) && ce.Code == "cms.request_failed" && ce.Hint == "" {
		ce.Hint = fmt.Sprintf("the import may have gone through; check the items with `reearth cms item list -m %s` before running it again", model)
	}
	return err
}
