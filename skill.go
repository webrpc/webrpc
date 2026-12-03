package webrpc

import _ "embed"

// Skill is the webrpc agent skill, skills/webrpc/SKILL.md. `webrpc-gen -skill`
// prints it, so agents get the guide that matches the installed version.
//
//go:embed skills/webrpc/SKILL.md
var Skill string
