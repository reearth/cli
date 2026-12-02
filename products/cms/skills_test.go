package cms

import (
	"regexp"
	"slices"
	"testing"
)

func TestSkills(t *testing.T) {
	skills := Product{}.Skills()
	if len(skills) == 0 {
		t.Fatal("no skills")
	}

	// Agents expect the name in the frontmatter to match the skill's folder,
	// both here and where `skills install` writes it (reearth-<name>/).
	entries, err := skillFiles.ReadDir("skills")
	if err != nil {
		t.Fatal(err)
	}
	var folders []string
	for _, e := range entries {
		b, err := skillFiles.ReadFile("skills/" + e.Name() + "/SKILL.md")
		if err != nil {
			t.Errorf("skills/%s: %v", e.Name(), err)
			continue
		}
		m := regexp.MustCompile(`\A---\r?\nname: (\S+)\r?\n`).FindStringSubmatch(string(b)) // a Windows checkout has CRLF
		if m == nil || m[1] != e.Name() {
			t.Errorf("skills/%s/SKILL.md: frontmatter name = %v, want %s", e.Name(), m, e.Name())
		}
		folders = append(folders, e.Name())
	}
	for _, s := range skills {
		if !slices.Contains(folders, "reearth-"+s.Name) {
			t.Errorf("%s: no folder skills/reearth-%s", s.Name, s.Name)
		}
		if s.Short == "" {
			t.Errorf("%s: no Short", s.Name)
		}
	}
	if len(folders) != len(skills) {
		t.Errorf("%d skill folders but %d skills in Skills()", len(folders), len(skills))
	}
}
