//go:build unix

package scripthost

import (
	"syscall"
	"time"
)

func limitProcess(timeout time.Duration) {
	cpu := uint64((timeout + 5*time.Second) / time.Second)
	_ = syscall.Setrlimit(syscall.RLIMIT_CPU, &syscall.Rlimit{Cur: cpu, Max: cpu})
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, 0, 10)
}
