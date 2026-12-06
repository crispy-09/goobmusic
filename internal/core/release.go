//go:build !goobdev

package core

// devBuild is false in every normal build: the source always checks signatures (see dev.go).
const devBuild = false
