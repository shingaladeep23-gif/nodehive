//go:build !windows

package main

// attachParentConsole is a no-op off Windows (only GUI-subsystem Windows builds
// detach from the parent console).
func attachParentConsole() {}
