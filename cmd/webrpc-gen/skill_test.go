package main

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/webrpc/webrpc"
)

// TestSkillFlag builds webrpc-gen and checks that -skill prints the embedded
// SKILL.md and the reference generated from the binary, including target
// options (read by running the binary itself).
func TestSkillFlag(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "webrpc-gen")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	out, err := exec.Command(bin, "-skill").Output()
	if err != nil {
		t.Fatalf("webrpc-gen -skill: %v", err)
	}
	got := string(out)

	for _, want := range []string{
		strings.TrimRight(webrpc.Skill, "\n"),
		"## This webrpc-gen",
		"- `-schema`: ",
		"- `golang`: `-client=false`",
		"- `typescript`: `-client=false`",
		"- `dart`: `-client=false`",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("webrpc-gen -skill output is missing %q", firstLine(want))
		}
	}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
