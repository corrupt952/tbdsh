package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/corrupt952/tbdsh/internal/table"
)

const maxZFileBytes = 4 << 20

var zFileMu sync.Mutex

type zDirEntry struct {
	Path      string `json:"path"`
	Visits    int64  `json:"visits"`
	LastVisit int64  `json:"last_visit"`
}

type zRankedEntry struct {
	entry         zDirEntry
	score         float64
	basenameMatch bool
}

var zSchema = rowSchema[zRankedEntry]{
	f64Column("score", func(r zRankedEntry) float64 { return r.score }),
	i64Column("visits", table.UnitNone, func(r zRankedEntry) int64 { return r.entry.Visits }),
	strColumn("path", func(r zRankedEntry) string { return r.entry.Path }),
}

func (s *Session) zDataFile() (string, bool) {
	s.mu.Lock()
	explicit, isSet := s.env["TBDSH_Z_FILE"]
	s.mu.Unlock()
	if isSet {
		return explicit, explicit != ""
	}
	home := s.homeDir()
	if home == "" {
		return "", false
	}
	return filepath.Join(home, ".config", "tbdsh", "z_dirs.json"), true
}

func loadZEntries(path string) ([]zDirEntry, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxZFileBytes))
	if err != nil || len(data) == 0 {
		return nil, err
	}
	var entries []zDirEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("%s is not a directory history: %w", path, err)
	}
	return entries, nil
}

func saveZEntriesAtomic(path string, entries []zDirEntry) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".z_dirs.*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	_ = os.Chmod(tmpName, 0o600)
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

func (s *Session) recordDirVisit(dir string) error {
	if s.isReadOnly() {
		return nil
	}
	path, ok := s.zDataFile()
	if !ok {
		return nil
	}
	zFileMu.Lock()
	defer zFileMu.Unlock()
	err := withZFileLock(path, func() error {
		entries, err := loadZEntries(path)
		if err != nil {
			return err
		}
		return saveZEntriesAtomic(path, withVisit(entries, dir, time.Now().Unix()))
	})
	if errors.Is(err, fs.ErrPermission) {
		return nil
	}
	return err
}

func withVisit(entries []zDirEntry, dir string, now int64) []zDirEntry {
	for i := range entries {
		if entries[i].Path == dir {
			entries[i].Visits++
			entries[i].LastVisit = now
			return entries
		}
	}
	return append(entries, zDirEntry{Path: dir, Visits: 1, LastVisit: now})
}

func zFrecencyScore(e zDirEntry, now int64) float64 {
	age := now - e.LastVisit
	visits := float64(e.Visits)
	switch {
	case age < 3600:
		return visits * 4
	case age < 86400:
		return visits * 2
	case age < 7*86400:
		return visits
	case age < 30*86400:
		return visits * 0.5
	default:
		return visits * 0.25
	}
}

func zMatchesOrdered(path string, terms []string) (matched bool, basenameMatch bool) {
	if len(terms) == 0 {
		return true, false
	}
	lowerPath := strings.ToLower(path)
	pos := 0
	for _, term := range terms {
		lowerTerm := strings.ToLower(term)
		idx := strings.Index(lowerPath[pos:], lowerTerm)
		if idx < 0 {
			return false, false
		}
		pos += idx + len(lowerTerm)
	}
	lastTerm := strings.ToLower(terms[len(terms)-1])
	return true, strings.Contains(strings.ToLower(filepath.Base(path)), lastTerm)
}

func (s *Session) rankedZEntries(query []string) ([]zRankedEntry, error) {
	path, ok := s.zDataFile()
	if !ok {
		return nil, nil
	}
	zFileMu.Lock()
	entries, err := loadZEntries(path)
	zFileMu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("z: %w", err)
	}

	now := time.Now().Unix()
	var ranked []zRankedEntry
	for _, e := range entries {
		if matched, basenameMatch := zMatchesOrdered(e.Path, query); matched {
			ranked = append(ranked, zRankedEntry{entry: e, score: zFrecencyScore(e, now), basenameMatch: basenameMatch})
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		switch {
		case a.basenameMatch != b.basenameMatch:
			return a.basenameMatch
		case a.score != b.score:
			return a.score > b.score
		case a.entry.LastVisit != b.entry.LastVisit:
			return a.entry.LastVisit > b.entry.LastVisit
		default:
			return a.entry.Path < b.entry.Path
		}
	})
	return ranked, nil
}

func (s *Session) builtinZ(args []string, stdout, stderr io.Writer) (*table.Table, int) {
	ctx := context.Background()
	switch {
	case len(args) == 0:
		return nil, s.jumpHome(ctx, stdout, stderr)
	case args[0] == "-l":
		ranked, err := s.rankedZEntries(args[1:])
		if err != nil {
			return nil, reportFailure(stderr, err)
		}
		return zSchema.build(ranked), 0
	case args[0] == "-" && len(args) > 1:
		return nil, reportFailure(stderr, tooManyArguments("z"))
	case args[0] == "-":
		return nil, s.returnToOldDirectory(ctx, "z", stdout, stderr)
	default:
		return nil, s.jumpToBestMatch(ctx, args, stderr)
	}
}

func (s *Session) jumpHome(ctx context.Context, stdout, stderr io.Writer) int {
	if home := s.homeDir(); home != "" && s.changeDirectory(ctx, "z", home, nil, stderr) == 0 {
		return 0
	}
	ranked, err := s.rankedZEntries(nil)
	if err != nil {
		return reportFailure(stderr, err)
	}
	for _, r := range ranked {
		fmt.Fprintf(stdout, "%.2f\t%s\n", r.score, r.entry.Path)
	}
	return 0
}

func (s *Session) jumpToBestMatch(ctx context.Context, query []string, stderr io.Writer) int {
	ranked, err := s.rankedZEntries(query)
	if err != nil {
		return reportFailure(stderr, err)
	}
	for _, r := range ranked {
		if info, err := os.Stat(r.entry.Path); err == nil && info.IsDir() {
			return s.changeDirectory(ctx, "z", r.entry.Path, nil, stderr)
		}
	}
	fmt.Fprintf(stderr, "z: no match for %q\n", strings.Join(query, " "))
	return 1
}
