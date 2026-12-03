package webrpc

import (
	"os/exec"
	"runtime/debug"
	"strings"
)

// Version of webrpc-gen tooling.
// Available as {{.WebrpcGenVersion}} variable in Go templates.
//
// The value can be injected during the build step (release builds do this):
//
//	CGO_ENABLED=0 go build -ldflags="-s -w -X github.com/webrpc/webrpc.VERSION=$$(git describe --tags)" ./cmd/webrpc-gen
//
// Alternatively, the value is inferred in the runtime from:
//  1. the module version Go records in the binary, set by
//     `go install github.com/webrpc/webrpc/cmd/webrpc-gen@latest` and by
//     `go tool webrpc-gen` in a module that requires webrpc
//  2. go.mod file (useful when running webrpc-gen as a tool from another Go module)
//  3. git history
var VERSION = ""

func init() {
	if VERSION == "" {
		VERSION = inferRuntimeVersion()
	}
}

func inferRuntimeVersion() string {
	if v := buildInfoVersion(); v != "" {
		return v
	}

	// $ go list -m -f {{.Version}} github.com/webrpc/webrpc
	// v0.22.0\n
	if out, _ := exec.Command("go", "list", "-m", "-f", "{{.Version}}", "github.com/webrpc/webrpc").Output(); len(out) > 0 {
		return strings.TrimSpace(string(out))
	}

	// $ git describe --tags
	// v0.15.1-6-g550333d\n
	if out, _ := exec.Command("git", "describe", "--tags").Output(); len(out) > 0 {
		return strings.TrimSpace(string(out))
	}

	return "unknown"
}

// buildInfoVersion returns the webrpc module version recorded in the binary's
// build info, or "" when there is none (a local build, or a replace directive).
func buildInfoVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}

	const modulePath = "github.com/webrpc/webrpc"

	// A build from a git checkout of webrpc records VCS info; git describe
	// gives a better version for those.
	if info.Main.Path == modulePath {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				return ""
			}
		}
	}

	mod := &info.Main
	if mod.Path != modulePath {
		mod = nil
		for _, dep := range info.Deps {
			if dep.Path == modulePath {
				mod = dep
				break
			}
		}
	}
	if mod == nil || mod.Replace != nil || mod.Version == "" || mod.Version == "(devel)" {
		return ""
	}
	return mod.Version
}
