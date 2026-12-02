package cms

import (
	"embed"

	"github.com/reearth/cli/sdk/core"
)

//go:embed skills
var skillFiles embed.FS

var _ core.SkillProduct = Product{}

func (Product) Skills() []core.Skill {
	return []core.Skill{
		{Name: "cms-public-api", Short: "Read and post CMS content from websites and maps", Content: skillFile("cms-public-api")},
		{Name: "cms-integration-api", Short: "Write scripts that change CMS content with an integration token", Content: skillFile("cms-integration-api")},
		{Name: "cms-webhook", Short: "Receive CMS webhooks and verify their signature", Content: skillFile("cms-webhook")},
	}
}

// skillFile reads skills/reearth-<name>/SKILL.md. The folder matches the name
// in the frontmatter, as agents expect, and the folder it is installed to.
func skillFile(name string) string {
	b, err := skillFiles.ReadFile("skills/reearth-" + name + "/SKILL.md")
	if err != nil {
		panic(err) // embedded; only a wrong name fails, which the tests catch
	}
	return string(b)
}
