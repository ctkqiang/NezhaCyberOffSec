//go:build windows

package runners

import (
	"os/exec"
	"time"
)

// setProcessGroup 在 Windows 上暂无进程组击杀实现，仅依赖默认的进程终止。
func setProcessGroup(cmd *exec.Cmd) {
	cmd.WaitDelay = 2 * time.Second
}
