package webrpc

import (
	"strings"
	"testing"
)

func TestSkill(t *testing.T) {
	front, _, ok := strings.Cut(strings.TrimPrefix(Skill, "---\n"), "\n---\n")
	if !strings.HasPrefix(Skill, "---\n") || !ok {
		t.Fatal("skills/webrpc/SKILL.md must start with YAML frontmatter")
	}
	if !strings.Contains(front, "\nname: webrpc\n") && !strings.HasPrefix(front, "name: webrpc\n") {
		t.Errorf("SKILL.md frontmatter must set name: webrpc, got:\n%s", front)
	}
	if !strings.Contains(front, "description: ") {
		t.Errorf("SKILL.md frontmatter must set a description")
	}
}
