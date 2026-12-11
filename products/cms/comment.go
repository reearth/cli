package cms

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	cmsapi "github.com/reearth/reearth-cms-api/go"
	"github.com/reearth/reearth-cms-api/go/cmsoapi"
	"github.com/spf13/cobra"

	"github.com/reearth/cli/sdk/cmdutil"
	"github.com/reearth/cli/sdk/core"
	"github.com/reearth/cli/sdk/output"
)

func newCmdComment(f *core.Factory, o *globalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "comment",
		Short: "Comment on items and assets, and list, update and delete comments",
		Long: `Comment on items and assets, and list, update and delete their comments.

comment item and comment asset add a comment. list, update and delete take
item or asset first; an item also takes its model (-m), as the API reaches
it through the model.

update asks for confirmation unless --yes is passed. delete cannot be
undone, so --yes is not enough: it asks you to type the comment ID, or
takes it with --confirm <comment-id>. Both are refused in safe mode (see
` + "`reearth cms --help`" + `).`,
	}
	item := newCmdCommentOn(f, o, "item", func(ctx context.Context, c *cmsapi.CMS, model, id, content string) error {
		return c.CommentToItemByModel(ctx, model, id, content)
	})
	asset := newCmdCommentOn(f, o, "asset", func(ctx context.Context, c *cmsapi.CMS, _, id, content string) error {
		return c.CommentToAsset(ctx, id, content)
	})
	cmd.AddCommand(item, asset, newCmdCommentList(f, o), newCmdCommentUpdate(f, o), newCmdCommentDelete(f, o))
	return cmd
}

// newCmdCommentOn makes the command that comments on an item or an asset.
// An item also takes its model (-m), as the API reaches it through the model.
// The hand-written SDK returns no comment, so the new comment's ID is not
// printed; comment list shows it. The generated client does return it, but
// moving to it changes this command's --json output, so it is left for later.
func newCmdCommentOn(f *core.Factory, o *globalOptions, target string, send func(ctx context.Context, c *cmsapi.CMS, model, id, content string) error) *cobra.Command {
	var content, model string
	example := "  $ reearth cms comment " + target + " 01j... "
	if target == "item" {
		example += "-m parks "
	}
	cmd := &cobra.Command{
		Use:     target + " <" + target + "-id>",
		Short:   "Add a comment to an " + target,
		Example: example + `-c "Checked"`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			c, err := o.client(cmd.Context(), f)
			if err != nil {
				return err
			}
			f.IO.StartProgress("Adding the comment…")
			err = send(cmd.Context(), c, model, id, content)
			f.IO.StopProgress()
			if err != nil {
				return apiError(err, target+" "+id)
			}
			p, err := f.Printer()
			if err != nil {
				return err
			}
			return p.Print(struct {
				Target  string `json:"target"`
				ID      string `json:"id"`
				Content string `json:"content"`
			}{target, id, content}, func() error {
				f.IO.Success("Commented on %s %s", target, id)
				return nil
			})
		},
	}
	cmd.Flags().StringVarP(&content, "content", "c", "", "Comment text (required)")
	_ = cmd.MarkFlagRequired("content")
	if target == "item" {
		addModelFlag(cmd, &model)
	}
	return cmd
}

// commentTarget is what list, update and delete act on: the comments of an
// item (in model) or of an asset.
type commentTarget struct {
	kind, id, model string
}

func (t commentTarget) String() string { return t.kind + " " + t.id }

// commentTargetArgs reads <item|asset> <id> from args and checks that an
// item has its model.
func commentTargetArgs(args []string, model string) (commentTarget, error) {
	t := commentTarget{kind: args[0], id: args[1], model: model}
	// checkEnum takes "" for an unset flag; here an empty kind is a mistake.
	if t.kind != "item" && t.kind != "asset" {
		return t, cmdutil.FlagErrorf("the first argument must be item or asset, not %q", t.kind)
	}
	if err := requireArg(t.id, t.kind); err != nil {
		return t, err
	}
	if t.kind == "item" && model == "" {
		return t, cmdutil.FlagErrorf("-m is required for an item's comments")
	}
	if t.kind == "asset" && model != "" {
		return t, cmdutil.FlagErrorf("-m is only for an item's comments")
	}
	return t, nil
}

func addCommentModelFlag(cmd *cobra.Command, model *string) {
	cmd.Flags().StringVarP(model, "model", "m", "", "Model ID or key of the item (required for an item)")
}

// The kind is a positional argument, not a subcommand, as comment item and
// comment asset already add a comment.
func newCmdCommentList(f *core.Factory, o *globalOptions) *cobra.Command {
	var model string
	cmd := &cobra.Command{
		Use:   "list <item|asset> <id>",
		Short: "List the comments on an item or an asset",
		Example: `  $ reearth cms comment list item 01j... -m parks
  $ reearth cms comment list asset 01j... --json=id,content`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			t, err := commentTargetArgs(args, model)
			if err != nil {
				return err
			}
			c, err := o.api(cmd.Context(), f, true)
			if err != nil {
				return err
			}
			f.IO.StartProgress("Fetching the comments…")
			var code int
			var body []byte
			if t.kind == "item" {
				res, rerr := c.ItemCommentListWithResponse(cmd.Context(), c.ws, c.project, t.model, t.id)
				if err = rerr; err == nil {
					code, body = res.StatusCode(), res.Body
				}
			} else {
				res, rerr := c.AssetCommentListWithResponse(cmd.Context(), c.ws, c.project, t.id)
				if err = rerr; err == nil {
					code, body = res.StatusCode(), res.Body
				}
			}
			f.IO.StopProgress()
			what := t.String()
			if err != nil {
				return apiError(err, what)
			}
			if err := checkStatus(code, body, what); err != nil {
				return err
			}
			var list struct {
				Comments []cmsoapi.Comment `json:"comments"`
			}
			if err := json.Unmarshal(body, &list); err != nil {
				return unexpectedResponse(what)
			}
			comments := orEmpty(list.Comments)

			p, err := f.Printer()
			if err != nil {
				return err
			}
			return p.Print(comments, func() error {
				if len(comments) == 0 {
					f.IO.Info("No comments on %s", what)
					return nil
				}
				cs := f.IO.Color()
				tb := p.Table("ID", "AUTHOR", "AUTHOR TYPE", "CONTENT", "CREATED")
				for _, cm := range comments {
					created := ""
					if cm.CreatedAt != nil {
						created = p.Time(*cm.CreatedAt)
					}
					tb.Row(deref(cm.Id), deref(cm.AuthorId), string(deref(cm.AuthorType)),
						// A comment can span lines; keep it on its row.
						strings.Join(strings.Fields(deref(cm.Content)), " "),
						output.Cell{Text: created, Style: cs.Dim})
				}
				return tb.Render()
			})
		},
	}
	addCommentModelFlag(cmd, &model)
	return cmd
}

func newCmdCommentUpdate(f *core.Factory, o *globalOptions) *cobra.Command {
	var model, content string
	cmd := &cobra.Command{
		Use: "update <item|asset> <id> <comment-id>",
		// view and edit are the CLI's verbs; cms keeps get and update.
		Aliases: []string{"edit"},
		Short:   "Change the text of a comment on an item or an asset",
		Example: `  $ reearth cms comment update item 01j... 01j... -m parks -c "Checked again" --yes
  $ reearth cms comment update asset 01j... 01j... -c "Fine" --yes`,
		Args: cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkSafeMode(f, "comment update"); err != nil {
				return err
			}
			if content == "" {
				return cmdutil.FlagErrorf("-c cannot be empty")
			}
			t, err := commentTargetArgs(args[:2], model)
			if err != nil {
				return err
			}
			id := args[2]
			if err := requireArg(id, "comment"); err != nil {
				return err
			}
			c, err := o.api(cmd.Context(), f, true)
			if err != nil {
				return err
			}
			// The prompt names the item but not its model: the item ID alone is unique.
			if err := f.Confirm(fmt.Sprintf("Update comment %s on %s?", id, t)); err != nil {
				return err
			}
			f.IO.StartProgress("Updating the comment…")
			var code int
			var body []byte
			if t.kind == "item" {
				res, rerr := c.ItemCommentUpdateWithResponse(cmd.Context(), c.ws, c.project, t.model, t.id, id,
					cmsoapi.ItemCommentUpdateJSONRequestBody{Content: &content})
				if err = rerr; err == nil {
					code, body = res.StatusCode(), res.Body
				}
			} else {
				res, rerr := c.AssetCommentUpdateWithResponse(cmd.Context(), c.ws, c.project, t.id, id,
					cmsoapi.AssetCommentUpdateJSONRequestBody{Content: &content})
				if err = rerr; err == nil {
					code, body = res.StatusCode(), res.Body
				}
			}
			f.IO.StopProgress()
			// A 404 may be for the model, the item or the asset, so name all.
			what := fmt.Sprintf("comment %s on %s", id, t)
			if err != nil {
				return apiError(err, what)
			}
			if err := checkStatus(code, body, what); err != nil {
				return err
			}
			var cm cmsoapi.Comment
			if err := json.Unmarshal(body, &cm); err != nil || deref(cm.Id) == "" {
				return unexpectedResponse(what)
			}
			f.IO.Success("Updated comment %s", deref(cm.Id))
			p, err := f.Printer()
			if err != nil {
				return err
			}
			return p.Print(cm, func() error {
				created := ""
				if cm.CreatedAt != nil {
					created = p.Time(*cm.CreatedAt)
				}
				return detail(f, p,
					[2]string{"id", deref(cm.Id)},
					[2]string{"author", deref(cm.AuthorId)},
					[2]string{"author type", string(deref(cm.AuthorType))},
					[2]string{"content", deref(cm.Content)},
					[2]string{"created", created},
				)
			})
		},
	}
	addCommentModelFlag(cmd, &model)
	cmd.Flags().StringVarP(&content, "content", "c", "", "New comment text (required)")
	_ = cmd.MarkFlagRequired("content")
	return cmd
}

func newCmdCommentDelete(f *core.Factory, o *globalOptions) *cobra.Command {
	var model, confirm string
	cmd := &cobra.Command{
		Use:   "delete <item|asset> <id> <comment-id>",
		Short: "Delete a comment on an item or an asset",
		Long: `Delete a comment on an item or an asset. It cannot be undone: the CMS has
no trash.

--yes is not enough. On a terminal, type the comment ID to confirm;
elsewhere, pass it again with --confirm.`,
		Example: `  $ reearth cms comment delete item 01j... 01j... -m parks
  $ reearth cms comment delete asset 01j... 01jc... --confirm 01jc...`,
		Args: cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkSafeMode(f, "comment delete"); err != nil {
				return err
			}
			t, err := commentTargetArgs(args[:2], model)
			if err != nil {
				return err
			}
			id := args[2]
			if err := requireArg(id, "comment"); err != nil {
				return err
			}
			c, err := o.api(cmd.Context(), f, true)
			if err != nil {
				return err
			}
			if err := confirmByName(f, id, confirm,
				fmt.Sprintf("This deletes comment %s on %s. It cannot be undone.", id, t)); err != nil {
				return err
			}
			f.IO.StartProgress("Deleting the comment…")
			var code int
			var body []byte
			if t.kind == "item" {
				res, rerr := c.ItemCommentDeleteWithResponse(cmd.Context(), c.ws, c.project, t.model, t.id, id)
				if err = rerr; err == nil {
					code, body = res.StatusCode(), res.Body
				}
			} else {
				res, rerr := c.AssetCommentDeleteWithResponse(cmd.Context(), c.ws, c.project, t.id, id)
				if err = rerr; err == nil {
					code, body = res.StatusCode(), res.Body
				}
			}
			f.IO.StopProgress()
			// A 404 may be for the model, the item or the asset, so name all.
			what := fmt.Sprintf("comment %s on %s", id, t)
			if err != nil {
				return apiError(err, what)
			}
			if err := checkStatus(code, body, what); err != nil {
				return err
			}
			return printDeleted(f, "comment", body, what)
		},
	}
	addCommentModelFlag(cmd, &model)
	cmd.Flags().StringVar(&confirm, "confirm", "", "The comment ID again, to delete without a prompt")
	return cmd
}
