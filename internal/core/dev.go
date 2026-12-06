//go:build goobdev

package core

// devBuild: built with -tags goobdev (tests and development tools), where StartSource may be given a checker that
// doesn't check signatures.
const devBuild = true
