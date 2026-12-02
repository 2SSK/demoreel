//go:build linux

package build

import (
	"os"
	"runtime"
	"strconv"

	"golang.org/x/sys/unix"
)

// LimitCPUs pins this process and every tool it starts to the last n cores. Tools like the voice engines and
// Chrome size their thread pools to the whole machine; affinity is the only limit they all respect. Children
// inherit the mask from the thread that starts them, so every thread of this process is pinned.
func LimitCPUs(n int) {
	total := runtime.NumCPU()
	if n <= 0 || n >= total {
		return
	}
	var set unix.CPUSet
	for c := total - n; c < total; c++ {
		set.Set(c)
	}
	tasks, err := os.ReadDir("/proc/self/task")
	if err != nil {
		_ = unix.SchedSetaffinity(0, &set)
		return
	}
	for _, t := range tasks {
		if tid, err := strconv.Atoi(t.Name()); err == nil {
			_ = unix.SchedSetaffinity(tid, &set)
		}
	}
}
