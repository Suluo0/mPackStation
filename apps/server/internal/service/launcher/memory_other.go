//go:build !windows

package launcher

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// systemMemoryMB 从 /proc/meminfo 读物理内存（Linux）。
//
// macOS 没有 /proc，会返回 ok=false，上层按「读不到」走保守估算并写进 notes。
func systemMemoryMB() (totalMB, availMB uint64, ok bool) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		// /proc/meminfo 的值单位是 kB。
		v, perr := strconv.ParseUint(fields[1], 10, 64)
		if perr != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			totalMB = v / 1024
		case "MemAvailable:":
			availMB = v / 1024
		}
	}
	if totalMB == 0 {
		return 0, 0, false
	}
	return totalMB, availMB, true
}
