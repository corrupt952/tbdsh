package sys

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

type DUOptions struct {
	MaxDepth      int
	Workers       int
	Exclude       []string
	OneFileSystem bool
	Summarize     bool
}

type DUEntry struct {
	Path          string
	DiskBytes     int64
	ApparentBytes int64
	Files         int64
	Dirs          int64
	Depth         int
}

type duTotals struct {
	diskBytes     int64
	apparentBytes int64
	files         int64
	dirs          int64
}

func (t *duTotals) add(o duTotals) {
	t.diskBytes += o.diskBytes
	t.apparentBytes += o.apparentBytes
	t.files += o.files
	t.dirs += o.dirs
}

func (t *duTotals) addFile(diskBytes, apparentBytes int64) {
	t.files++
	t.diskBytes += diskBytes
	t.apparentBytes += apparentBytes
}

type duNode struct {
	duTotals
	path   string
	depth  int
	parent *duNode
}

type duTask struct {
	node *duNode
	rel  string
	dev  uint64
}

func (t duTask) child(name string, dev uint64) duTask {
	return duTask{
		node: &duNode{
			path:   filepath.Join(t.node.path, name),
			depth:  t.node.depth + 1,
			parent: t.node,
		},
		rel: filepath.Join(t.rel, name),
		dev: dev,
	}
}

type duRun struct {
	absRoot string
	rootDev uint64
	opts    DUOptions

	mu       sync.Mutex
	firstErr error
}

func (r *duRun) recordErr(err error) {
	r.mu.Lock()
	if r.firstErr == nil {
		r.firstErr = err
	}
	r.mu.Unlock()
}

func (r *duRun) walk(ctx context.Context, displayRoot string, newScanner func() func(fullPath string, task duTask) []duTask) ([]DUEntry, error) {
	if err := checkReadableDir(r.absRoot); err != nil {
		return nil, err
	}
	root := &duNode{path: displayRoot}
	nodes := []*duNode{root}
	var mu sync.Mutex

	err := parallelWalk(ctx, r.opts.Workers, duTask{node: root, dev: r.rootDev}, func() func(duTask) []duTask {
		scan := newScanner()
		return func(task duTask) []duTask {
			children := scan(filepath.Join(r.absRoot, task.rel), task)
			mu.Lock()
			for _, child := range children {
				nodes = append(nodes, child.node)
			}
			mu.Unlock()
			return children
		}
	})
	if err != nil {
		return nil, err
	}
	if r.firstErr != nil && len(nodes) == 1 && root.files == 0 && root.dirs == 0 {
		return nil, r.firstErr
	}
	return rollupAndFormat(nodes, r.opts.MaxDepth, r.opts.Summarize), nil
}

func singleFileUsage(path string, diskBytes, apparentBytes int64) []DUEntry {
	return []DUEntry{{Path: path, DiskBytes: diskBytes, ApparentBytes: apparentBytes, Files: 1}}
}

func (o *DUOptions) isExcluded(relPath, baseName string) bool {
	if len(o.Exclude) == 0 {
		return false
	}
	relSlash := filepath.ToSlash(relPath)
	for _, pat := range o.Exclude {
		if pat == "" {
			continue
		}
		if pat == baseName {
			return true
		}
		if matched, err := filepath.Match(pat, baseName); err == nil && matched {
			return true
		}
		if strings.ContainsRune(pat, '/') || strings.ContainsRune(pat, filepath.Separator) {
			patSlash := filepath.ToSlash(pat)
			if matched, err := filepath.Match(patSlash, relSlash); err == nil && matched {
				return true
			}
			if matched, err := filepath.Match(patSlash, "./"+relSlash); err == nil && matched {
				return true
			}
		}
	}
	return false
}

func checkExcludePatterns(patterns []string) error {
	for _, pattern := range patterns {
		if _, err := filepath.Match(filepath.ToSlash(pattern), "x"); err != nil {
			return fmt.Errorf("exclude pattern %q: %w", pattern, err)
		}
	}
	return nil
}

func DiskUsage(ctx context.Context, rootPath string, opts DUOptions) ([]DUEntry, error) {
	if rootPath == "" {
		rootPath = "."
	}
	cleanRoot := filepath.Clean(rootPath)
	absRoot, err := filepath.Abs(cleanRoot)
	if err != nil {
		return nil, err
	}
	if err := checkExcludePatterns(opts.Exclude); err != nil {
		return nil, err
	}
	opts.Workers = workerCount(opts.Workers)
	return diskUsageImpl(ctx, absRoot, cleanRoot, opts)
}

func rollupAndFormat(nodes []*duNode, maxDepth int, summarize bool) []DUEntry {
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].depth != nodes[j].depth {
			return nodes[i].depth > nodes[j].depth
		}
		return nodes[i].path < nodes[j].path
	})
	for _, n := range nodes {
		if n.parent != nil {
			n.parent.add(n.duTotals)
		}
	}
	out := make([]DUEntry, 0, len(nodes))
	for _, n := range nodes {
		if summarize {
			if n.depth != 0 {
				continue
			}
		} else if maxDepth > 0 && n.depth > maxDepth {
			continue
		}
		out = append(out, DUEntry{
			Path:          n.path,
			DiskBytes:     n.diskBytes,
			ApparentBytes: n.apparentBytes,
			Files:         n.files,
			Dirs:          n.dirs,
			Depth:         n.depth,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Path < out[j].Path
	})
	return out
}
