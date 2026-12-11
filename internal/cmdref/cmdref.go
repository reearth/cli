// Package cmdref renders the command reference published at
// https://cli.reearth.io/: one HTML page with every visible command,
// its usage, description, flags and examples, built from the command tree.
package cmdref

import (
	"bytes"
	_ "embed"
	"errors"
	"html/template"
	"regexp"
	"strings"

	"github.com/reearth/cli/sdk/cmdtree"
)

//go:embed page.html.tmpl
var pageTmpl string

// A Windows checkout may have CRLF line endings in the embedded files; the
// page is the same on every OS, so they are dropped before use.
var page = template.Must(template.New("page").Funcs(template.FuncMap{
	"anchor": Anchor,
	"prose":  prose,
	"flag":   flagName,
}).Parse(strings.ReplaceAll(pageTmpl, "\r\n", "\n")))

// entry is a command as the page shows it.
type entry struct {
	cmdtree.Command
	// Label is the path without the root's name, for the table of contents.
	Label string
	// Depth is 1 for a top-level command.
	Depth int
	// Inherited lists the flags this command takes from its ancestors below
	// the root; the root's are the global flags.
	Inherited []inherited
}

type inherited struct {
	From  string
	Flags []cmdtree.Flag
}

// group is a top-level command and everything under it.
type group struct {
	Commands []entry
}

// HTML renders the reference for the commands Walk returns. The first
// command must be the root; its flags are listed once as global flags.
// version is the release the commands come from, shown on the page; pass ""
// for a development build.
func HTML(cmds []cmdtree.Command, version string) ([]byte, error) {
	if len(cmds) == 0 {
		return nil, errors.New("cmdref: no commands")
	}
	root := cmds[0]
	byPath := map[string]cmdtree.Command{}
	for _, c := range cmds {
		byPath[c.Path] = c
	}
	var groups []group
	var topics []entry
	for _, c := range cmds[1:] {
		f := strings.Fields(c.Path)
		e := entry{Command: c, Label: strings.Join(f[1:], " "), Depth: len(f) - 1}
		// A flag of the same name nearer the command hides an ancestor's.
		seen := map[string]bool{}
		for _, x := range c.Flags {
			seen[x.Name] = true
		}
		for i := len(f) - 1; i >= 2; i-- {
			parent := byPath[strings.Join(f[:i], " ")]
			var fl []cmdtree.Flag
			for _, x := range parent.Flags {
				if x.Persistent && !seen[x.Name] {
					seen[x.Name] = true
					fl = append(fl, x)
				}
			}
			if len(fl) > 0 {
				e.Inherited = append(e.Inherited, inherited{From: parent.Path, Flags: fl})
			}
		}
		if c.Topic {
			topics = append(topics, e)
			continue
		}
		if e.Depth == 1 || len(groups) == 0 {
			groups = append(groups, group{})
		}
		groups[len(groups)-1].Commands = append(groups[len(groups)-1].Commands, e)
	}
	// The root's persistent flags work with every command; its local ones,
	// such as --version, only with the root itself. A subcommand flag of the
	// same name would hide a global one there; no command defines one.
	var global, rootOnly []cmdtree.Flag
	for _, x := range root.Flags {
		if x.Persistent {
			global = append(global, x)
		} else {
			rootOnly = append(rootOnly, x)
		}
	}
	var b bytes.Buffer
	err := page.Execute(&b, struct {
		Root             cmdtree.Command
		Version          string
		Global, RootOnly []cmdtree.Flag
		Groups           []group
		Topics           []entry
	}{root, version, global, rootOnly, groups, topics})
	return b.Bytes(), err
}

// Anchor is the fragment that links to a command: "reearth cms item list"
// becomes "cms-item-list". The root is "reearth".
func Anchor(path string) string {
	f := strings.Fields(path)
	if len(f) > 1 {
		f = f[1:]
	}
	return strings.Join(f, "-")
}

func flagName(f cmdtree.Flag) string {
	s := "--" + f.Name
	if f.Shorthand != "" {
		s = "-" + f.Shorthand + ", " + s
	}
	return s
}

var reCode = regexp.MustCompile("`([^`]+)`")

// prose turns a Long into HTML. Paragraphs are separated by blank lines.
// Lines within a paragraph are joined, except in blocks with indented lines,
// which stay preformatted, and in lists, whose lines start with "- ".
// `text` becomes code.
//
// It reads the plain text written for --help, not Markdown: a list must
// start its paragraph, backticks in a preformatted block stay as they are,
// and cobra's "#### Linux:" in the completion help shows as written.
func prose(s string) template.HTML {
	var out strings.Builder
	s = strings.ReplaceAll(s, "\r\n", "\n")
	for _, para := range strings.Split(strings.TrimSpace(s), "\n\n") {
		para = strings.Trim(para, "\n")
		if para == "" {
			continue
		}
		lines := strings.Split(para, "\n")
		switch {
		case indented(lines):
			out.WriteString("<pre>" + template.HTMLEscapeString(para) + "</pre>\n")
		case strings.HasPrefix(lines[0], "- "):
			out.WriteString("<ul>\n")
			for _, item := range listItems(lines) {
				out.WriteString("<li>" + inline(item) + "</li>\n")
			}
			out.WriteString("</ul>\n")
		default:
			out.WriteString("<p>" + inline(strings.Join(lines, " ")) + "</p>\n")
		}
	}
	return template.HTML(out.String())
}

// indented reports whether a paragraph is laid out by hand, such as a
// table of settings or commands, and must keep its line breaks.
func indented(lines []string) bool {
	for _, l := range lines {
		if strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t") {
			return !strings.HasPrefix(lines[0], "- ")
		}
	}
	return false
}

// listItems joins the continuation lines of each "- " item.
func listItems(lines []string) []string {
	var items []string
	for _, l := range lines {
		if strings.HasPrefix(l, "- ") || len(items) == 0 {
			items = append(items, strings.TrimPrefix(l, "- "))
			continue
		}
		items[len(items)-1] += " " + strings.TrimSpace(l)
	}
	return items
}

func inline(s string) string {
	return reCode.ReplaceAllString(template.HTMLEscapeString(s), "<code>$1</code>")
}
