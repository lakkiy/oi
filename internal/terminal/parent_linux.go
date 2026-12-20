package terminal

import (
	"fmt"
	"os"
	"strings"
)

func parentIdentity() string {
	pid := os.Getppid()
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return ""
	}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}
	// Start ticks in /proc are relative to this boot. The executable name
	// may contain spaces or parentheses, so parse beyond its last ')'.
	s := string(stat)
	start, end := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if start < 0 || end <= start || !shell(s[start+1:end]) {
		return ""
	}
	fields := strings.Fields(s[end+1:])
	if len(fields) < 20 || fields[4] == "0" {
		return ""
	}
	return fmt.Sprintf("linux:%s:%s:%d:%s", strings.TrimSpace(string(boot)), fields[4], pid, fields[19])
}
