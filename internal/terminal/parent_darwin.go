package terminal

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func parentIdentity() string {
	pid := os.Getppid()
	info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || info.Eproc.Tdev < 0 || !shell(unix.ByteSliceToString(info.Proc.P_comm[:])) {
		return ""
	}
	return fmt.Sprintf("darwin:%d:%d:%d", info.Eproc.Tdev, pid, info.Proc.P_starttime.Nano())
}
