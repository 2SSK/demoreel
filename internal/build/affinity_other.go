//go:build !linux

package build

// LimitCPUs is a no-op where CPU affinity isn't available; the worker pools still respect the budget.
func LimitCPUs(int) {}
