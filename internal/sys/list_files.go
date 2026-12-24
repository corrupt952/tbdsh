package sys

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

type FileEntry struct {
	Name  string
	Path  string
	Kind  string
	Size  int64
	Mode  string
	Mtime int64
}

func fileKind(mode os.FileMode) string {
	switch {
	case mode&os.ModeSymlink != 0:
		return "symlink"
	case mode.IsDir():
		return "dir"
	case mode.IsRegular():
		return "file"
	case mode&os.ModeNamedPipe != 0:
		return "fifo"
	case mode&os.ModeSocket != 0:
		return "socket"
	case mode&os.ModeDevice != 0:
		if mode&os.ModeCharDevice != 0 {
			return "char"
		}
		return "block"
	default:
		return "other"
	}
}

func makeFileEntry(name, path string, info os.FileInfo) FileEntry {
	m := info.Mode()
	return FileEntry{
		Name:  name,
		Path:  path,
		Kind:  fileKind(m),
		Size:  info.Size(),
		Mode:  m.String(),
		Mtime: info.ModTime().Unix(),
	}
}

func ListFiles(ctx context.Context, rootPath string, recursive bool, showHidden bool) ([]FileEntry, error) {
	if rootPath == "" {
		rootPath = "."
	}
	cleanRoot := filepath.Clean(rootPath)
	info, err := os.Lstat(cleanRoot)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []FileEntry{makeFileEntry(filepath.Base(cleanRoot), cleanRoot, info)}, nil
	}

	if err := checkReadableDir(cleanRoot); err != nil {
		return nil, err
	}

	var results []FileEntry
	if recursive {
		results, err = listTree(ctx, cleanRoot, showHidden)
	} else {
		results, err = listDir(ctx, cleanRoot, showHidden)
	}
	if err != nil {
		return nil, err
	}
	sort.Slice(results, func(i, j int) bool {
		return results[i].Path < results[j].Path
	})
	return results, nil
}

func listDir(ctx context.Context, dir string, showHidden bool) ([]FileEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]FileEntry, 0, len(entries))
	for _, de := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := de.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		fi, err := de.Info()
		if err != nil {
			continue
		}
		out = append(out, makeFileEntry(name, filepath.Join(dir, name), fi))
	}
	return out, nil
}

func listTree(ctx context.Context, root string, showHidden bool) ([]FileEntry, error) {
	var (
		mu      sync.Mutex
		results []FileEntry
	)
	visit := func(dir string) []string {
		local, err := listDir(ctx, dir, showHidden)
		if err != nil {
			return nil
		}
		var subDirs []string
		for _, entry := range local {
			if entry.Kind == "dir" {
				subDirs = append(subDirs, entry.Path)
			}
		}
		mu.Lock()
		results = append(results, local...)
		mu.Unlock()
		return subDirs
	}
	err := parallelWalk(ctx, workerCount(0), root, func() func(string) []string { return visit })
	return results, err
}
