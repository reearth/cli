package cmdref

import (
	"strings"
	"testing"

	"github.com/reearth/cli/sdk/cmdtree"
)

func TestProse(t *testing.T) {
	// CRLF, as in a Windows checkout of the help topics, renders the same.
	got := string(prose("Read the `items`\r\nof a model.\r\n\r\n\r\n- one\n  more\n- two\n\nSettings:\n  output   Format\n\n<b>"))
	for _, want := range []string{
		"<p>Read the <code>items</code> of a model.</p>",
		"<li>one more</li>\n<li>two</li>",
		"<pre>Settings:\n  output   Format</pre>",
		"<p>&lt;b&gt;</p>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestHTML(t *testing.T) {
	b, err := HTML([]cmdtree.Command{
		{Path: "reearth", Flags: []cmdtree.Flag{{Name: "json", Type: "string", Usage: "Output JSON", Persistent: true}, {Name: "version", Type: "bool"}}},
		{Path: "reearth cms", Short: "Manage CMS", Flags: []cmdtree.Flag{{Name: "project", Shorthand: "p", Type: "string", Persistent: true}}},
		{Path: "reearth cms item", Short: "Items", Flags: []cmdtree.Flag{{Name: "model", Shorthand: "m", Type: "string", Persistent: true}}},
		{Path: "reearth cms item list", Short: "List items", Flags: []cmdtree.Flag{{Name: "project", Type: "string"}}, Aliases: []string{"ls"}, Example: "  $ reearth cms item list -m parks"},
		{Path: "reearth cms item get", Short: "Get an item", Example: `  $ reearth cms item get <id> --jq '.a & "b"'`},
		{Path: "reearth formatting", Usage: "reearth help formatting", Topic: true, Long: "How output works"},
	}, "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{
		`<h2><a href="#cms">reearth cms</a></h2>`,
		`<h3><a href="#cms-item-list">reearth cms item list</a></h3>`,
		`<li class="d3"><a href="#cms-item-list">cms item list</a></li>`,
		`Flags of <code>reearth cms</code>`,
		`<code>-p, --project</code>`,
		`Aliases: <code>ls</code>`,
		"Flags of <code>reearth</code> alone",
		`$ reearth cms item list -m parks`,
		`<section id="formatting">`,
		`$ reearth cms item get &lt;id&gt; --jq &#39;.a &amp; &#34;b&#34;&#39;`,
		"This page is for version 1.2.3.",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	// --version is the root's alone, not a global flag.
	global := s[strings.Index(s, `id="global-flags"`):strings.Index(s, "alone</h4>")]
	if strings.Contains(global, "--version") {
		t.Error("--version is listed as a global flag")
	}
	// item list defines --project itself, so cms's is not repeated; it
	// still inherits -m from item.
	list := s[strings.Index(s, `<section id="cms-item-list">`):]
	list = list[:strings.Index(list, "</section>")]
	if strings.Contains(list, "Flags of <code>reearth cms</code>") || !strings.Contains(list, "Flags of <code>reearth cms item</code>") {
		t.Errorf("inherited flags of item list:\n%s", list)
	}
	if !strings.Contains(s, "$ reearth cms item list -m parks") {
		t.Error("example missing")
	}
}
