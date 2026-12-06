package controller

import (
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

func openedPlanPath(f *os.File) (string, error) {
	var path [unix.PathMax]byte
	// FcntlInt takes the address as an integer. Keep the buffer pinned
	// until the kernel has written the path.
	var pin runtime.Pinner
	pin.Pin(&path)
	defer pin.Unpin()
	_, err := unix.FcntlInt(f.Fd(), unix.F_GETPATH, int(uintptr(unsafe.Pointer(&path[0]))))
	if err != nil {
		return "", err
	}
	return unix.ByteSliceToString(path[:]), nil
}
