//go:build unix

package runners

import (
	"os/exec"
	"syscall"
	"time"
)

// setProcessGroup 把子进程放入独立进程组，并在取消/超时时击杀整个进程组，
// 避免工具派生的子进程（如 nmap 的子任务）残留并阻塞输出管道。
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 2 * time.Second
}
