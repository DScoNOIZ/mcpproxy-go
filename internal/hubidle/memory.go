package hubidle

import (
	"os"
	"strconv"
	"strings"
)

// pssRollupPath is the Linux kernel's per-process memory summary. PSS is
// preferred over RSS because shared pages (the Go runtime, mmapped libraries)
// are split among their users instead of being counted whole.
const pssRollupPath = "/proc/self/smaps_rollup"

// ReadPSS returns the process's proportional set size in KiB, or 0 when the
// platform does not expose smaps_rollup (non-Linux). It is a measurement for
// the unload log, never a decision input.
func ReadPSS() int64 {
	data, err := os.ReadFile(pssRollupPath)
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "Pss:" {
			continue
		}
		kb, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return 0
		}
		return kb
	}
	return 0
}
