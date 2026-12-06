package controller

import (
	"os"
	"path/filepath"
	"strconv"
)

func openedPlanPath(f *os.File) (string, error) {
	if path, err := os.Readlink("/proc/self/fd/" + strconv.FormatUint(uint64(f.Fd()), 10)); err == nil {
		return path, nil
	}

	// Procfs may be absent or inaccessible. Resolve the original name;
	// the caller checks that the result still names the open file.
	path := f.Name()
	if !filepath.IsAbs(path) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		// Preserve symlink traversal before any .. component.
		path = cwd + string(filepath.Separator) + path
	}
	return filepath.EvalSymlinks(path)
}
