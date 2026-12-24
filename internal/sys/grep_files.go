package sys

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	grepReadBufSize = 64 * 1024
	binaryProbeSize = 512
)

type GrepMatch struct {
	Path   string
	LineNo int64
	Line   string
}

type grepTarget struct {
	path  string
	named bool
}

func GrepFiles(ctx context.Context, pattern string, paths []string, recursive bool, ignoreCase bool, maxMatches int) ([]GrepMatch, error) {
	expr := pattern
	if ignoreCase {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, err
	}

	targets, err := grepTargets(ctx, paths, recursive)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, nil
	}

	workers := workerCount(0)
	if len(targets) < workers {
		workers = len(targets)
	}

	indexes := make(chan int, len(targets))
	for i := range targets {
		indexes <- i
	}
	close(indexes)

	results := newGrepResults(len(targets), maxMatches)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			reader := bufio.NewReaderSize(nil, grepReadBufSize)
			for index := range indexes {
				if ctx.Err() != nil || results.full() {
					return
				}
				target := targets[index]
				matches, err := grepSingleFile(ctx, target.path, re, reader, maxMatches)
				if !target.named {
					err = nil
				}
				results.record(index, matches, err)
			}
		}()
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results.collect()
}

type grepResults struct {
	limit    int
	enough   int32
	mu       sync.Mutex
	matches  [][]GrepMatch
	errs     []error
	done     []bool
	complete int
	found    int
}

func newGrepResults(targets, limit int) *grepResults {
	return &grepResults{
		limit:   limit,
		matches: make([][]GrepMatch, targets),
		errs:    make([]error, targets),
		done:    make([]bool, targets),
	}
}

func (r *grepResults) full() bool {
	return atomic.LoadInt32(&r.enough) != 0
}

func (r *grepResults) record(index int, matches []GrepMatch, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.matches[index], r.errs[index], r.done[index] = matches, err, true
	for r.complete < len(r.done) && r.done[r.complete] {
		r.found += len(r.matches[r.complete])
		r.complete++
	}
	if r.limit > 0 && r.found >= r.limit {
		atomic.StoreInt32(&r.enough, 1)
	}
}

func (r *grepResults) collect() ([]GrepMatch, error) {
	var all []GrepMatch
	for i, matches := range r.matches {
		if r.errs[i] != nil {
			return nil, r.errs[i]
		}
		all = append(all, matches...)
		if r.limit > 0 && len(all) >= r.limit {
			return all[:r.limit], nil
		}
	}
	return all, nil
}

func grepTargets(ctx context.Context, paths []string, recursive bool) ([]grepTarget, error) {
	if len(paths) == 0 {
		paths = []string{"."}
	}

	var targets []grepTarget
	for _, p := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		clean := filepath.Clean(p)
		info, err := os.Stat(clean)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			targets = append(targets, grepTarget{path: clean, named: true})
			continue
		}
		if err := checkReadableDir(clean); err != nil {
			return nil, err
		}
		found, err := filesBelow(ctx, clean, recursive)
		if err != nil {
			return nil, err
		}
		for _, path := range found {
			targets = append(targets, grepTarget{path: path})
		}
	}

	sort.Slice(targets, func(i, j int) bool {
		return targets[i].path < targets[j].path
	})
	return targets, nil
}

func filesBelow(ctx context.Context, dir string, recursive bool) ([]string, error) {
	var files []string
	if !recursive {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, de := range entries {
			if de.Type().IsRegular() {
				files = append(files, filepath.Join(dir, de.Name()))
			}
		}
		return files, nil
	}
	followedRoot := strings.TrimSuffix(dir, string(os.PathSeparator)) + string(os.PathSeparator)
	err := filepath.WalkDir(followedRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.Type().IsRegular() {
			files = append(files, path)
		}
		return nil
	})
	return files, err
}

func grepSingleFile(ctx context.Context, path string, re *regexp.Regexp, reader *bufio.Reader, maxMatches int) ([]GrepMatch, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	reader.Reset(f)
	header, err := reader.Peek(binaryProbeSize)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if bytes.IndexByte(header, 0) >= 0 {
		return nil, nil
	}

	var out []GrepMatch
	var lineNo int64
	for ctx.Err() == nil {
		line, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return out, err
		}
		if line == "" {
			break
		}
		lineNo++
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if re.MatchString(line) {
			out = append(out, GrepMatch{Path: path, LineNo: lineNo, Line: line})
			if maxMatches > 0 && len(out) >= maxMatches {
				break
			}
		}
	}
	return out, nil
}
