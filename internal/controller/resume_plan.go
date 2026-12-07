package controller

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// PlanFile holds the path shown to users and the resolved path used for resume.
type PlanFile struct {
	Path         string
	ResolvedPath string
	Contents     []byte
}

// ReadPlanFile opens the supplied path before resolving its resume identity.
// The kernel handles symlinks and permissions along the original path, and
// the contents come from the same file descriptor used to verify the identity.
func ReadPlanFile(path string) (PlanFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return PlanFile{}, err
	}
	defer f.Close()

	resolved, err := resolvedPlanPath(f)
	if err != nil {
		return PlanFile{}, err
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return PlanFile{}, err
	}
	if slices.Contains(strings.Split(path, string(filepath.Separator)), "..") {
		path = resolved
	} else if !filepath.IsAbs(path) {
		cwd, err := os.Getwd()
		if err != nil {
			return PlanFile{}, err
		}
		path = filepath.Join(cwd, path)
	}
	return PlanFile{Path: filepath.Clean(path), ResolvedPath: resolved, Contents: raw}, nil
}

func resolvedPlanPath(f *os.File) (string, error) {
	resolved, err := openedPlanPath(f)
	if err != nil {
		return "", fmt.Errorf("resolve opened plan %q: %w", f.Name(), err)
	}
	// Check for a stale or retargeted path without following a replacement
	// symlink at the resolved name.
	opened, err := f.Stat()
	if err != nil {
		return "", err
	}
	if current, err := os.Lstat(resolved); err != nil || !os.SameFile(opened, current) {
		return "", fmt.Errorf("opened plan %q no longer matches its resolved path %q", f.Name(), resolved)
	}
	return resolved, nil
}

func (cfg runConfig) resumePlanPath() string {
	if cfg.ResolvedPlanPath != "" {
		return cfg.ResolvedPlanPath
	}
	// Older configurations only have PlanPath. Use it literally since an
	// alias can have changed since the run started.
	return cfg.PlanPath
}
