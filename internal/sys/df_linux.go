//go:build linux

package sys

import (
	"bufio"
	"os"
	"sort"
	"strings"
	"sync"

	"golang.org/x/sys/unix"
)

type mountRecord struct {
	mount  string
	fsType string
	source string
}

func parseMountInfo() ([]mountRecord, error) {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var records []mountRecord
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		sep := strings.Index(line, " - ")
		if sep < 0 {
			continue
		}
		left := strings.Fields(line[:sep])
		right := strings.Fields(line[sep+3:])
		if len(left) < 5 || len(right) < 2 {
			continue
		}
		mount := unescapeMountPath(left[4])
		fsType := right[0]
		source := unescapeMountPath(right[1])
		records = append(records, mountRecord{
			mount:  mount,
			fsType: fsType,
			source: source,
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

func unescapeMountPath(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) &&
			s[i+1] >= '0' && s[i+1] <= '7' &&
			s[i+2] >= '0' && s[i+2] <= '7' &&
			s[i+3] >= '0' && s[i+3] <= '7' {
			val := ((s[i+1] - '0') << 6) | ((s[i+2] - '0') << 3) | (s[i+3] - '0')
			b.WriteByte(val)
			i += 3
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func statfsUsage(path string) (DFEntry, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return DFEntry{}, err
	}
	bsize := uint64(st.Frsize)
	if bsize == 0 {
		bsize = uint64(st.Bsize)
	}
	return usageFromBlocks(st.Blocks, st.Bfree, st.Bavail, bsize), nil
}

func statfsRecord(rec mountRecord) (DFEntry, bool) {
	entry, err := statfsUsage(rec.mount)
	if err != nil || entry.TotalBytes == 0 {
		return DFEntry{}, false
	}
	entry.Filesystem = rec.source
	entry.FSType = rec.fsType
	entry.Mount = rec.mount
	return entry, true
}

func diskFreePathImpl(absPath string) (DFEntry, error) {
	entry, err := statfsUsage(absPath)
	if err != nil {
		return DFEntry{}, err
	}
	entry.Mount = absPath

	if records, err := parseMountInfo(); err == nil {
		bestLen := -1
		for _, rec := range records {
			if absPath == rec.mount ||
				rec.mount == "/" ||
				strings.HasPrefix(absPath, rec.mount+"/") {
				if len(rec.mount) > bestLen {
					bestLen = len(rec.mount)
					entry.Filesystem = rec.source
					entry.FSType = rec.fsType
					entry.Mount = rec.mount
				}
			}
		}
	}
	return entry, nil
}

func diskFreeAllImpl() ([]DFEntry, error) {
	records, err := parseMountInfo()
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, nil
	}

	results := make([]DFEntry, len(records))
	valid := make([]bool, len(records))

	workers := 8
	if len(records) < workers {
		workers = len(records)
	}
	ch := make(chan int, len(records))
	for i := range records {
		ch <- i
	}
	close(ch)

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for i := range ch {
				if e, ok := statfsRecord(records[i]); ok {
					results[i] = e
					valid[i] = true
				}
			}
		}()
	}
	wg.Wait()

	out := make([]DFEntry, 0, len(records))
	for i := range records {
		if valid[i] {
			out = append(out, results[i])
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Mount < out[j].Mount
	})
	return out, nil
}
