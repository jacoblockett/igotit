// Package buildinfo exposes the release tag supplied by the release packager.
package buildinfo

// Tag is set with -ldflags=-X for release builds. Source builds are untagged.
var Tag = "dev"
