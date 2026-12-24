//go:build !linux && !darwin

package sys

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

func diskUsageImpl(ctx context.Context, absRoot, displayRoot string, opts DUOptions) ([]DUEntry, error) {
	fi, err := os.Lstat(absRoot)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return singleFileUsage(displayRoot, fi.Size(), fi.Size()), nil
	}

	run := &duRun{absRoot: absRoot, opts: opts}
	return run.walk(ctx, displayRoot, func() func(string, duTask) []duTask {
		return run.scanDir
	})
}

func (r *duRun) scanDir(fullPath string, task duTask) []duTask {
	entries, err := os.ReadDir(fullPath)
	if err != nil {
		if !errors.Is(err, fs.ErrPermission) && !errors.Is(err, fs.ErrNotExist) {
			r.recordErr(err)
		}
		return nil
	}
	var children []duTask
	for _, de := range entries {
		name := de.Name()
		if r.opts.isExcluded(filepath.Join(task.rel, name), name) {
			continue
		}
		if de.IsDir() {
			task.node.dirs++
			children = append(children, task.child(name, 0))
			continue
		}
		info, err := de.Info()
		if err != nil {
			continue
		}
		task.node.addFile(info.Size(), info.Size())
	}
	return children
}
