//go:build linux || darwin

package telemetry

import "syscall"

func diskFreeMB() *int64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err != nil {
		return nil
	}
	free := int64(st.Bavail) * int64(st.Bsize) / 1048576
	return &free
}
