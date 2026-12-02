//go:build linux || darwin || freebsd

package build

import "syscall"

// LowerPriority makes this process (and every tool it starts: voices, ffmpeg, Chrome) yield the CPU to
// interactive apps, so a long build never makes the desktop sluggish.
func LowerPriority() {
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, 0, 10)
}
