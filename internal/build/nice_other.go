//go:build !(linux || darwin || freebsd)

package build

// LowerPriority is a no-op on this platform.
func LowerPriority() {}
