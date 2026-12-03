package skills

import "embed"

// FS embeds the canonical igotit skill package for standalone `igi setup`.
//
//go:embed igotit
var FS embed.FS
