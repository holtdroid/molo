package doctor

import (
	"os"
	"syscall"
)

func mountBinder() error {
	dir, err := os.MkdirTemp("", "molo-binderfs-")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	if err := syscall.Mount("binder", dir, "binder", 0, ""); err != nil {
		return err
	}
	return syscall.Unmount(dir, 0)
}

func freeDisk(path string) (uint64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return 0, err
	}
	return s.Bavail * uint64(s.Bsize), nil
}
