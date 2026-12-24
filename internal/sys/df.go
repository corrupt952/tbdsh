package sys

import "path/filepath"

type DFEntry struct {
	Filesystem string
	FSType     string
	Mount      string
	TotalBytes int64
	UsedBytes  int64
	AvailBytes int64
	UsePct     float64
}

func DiskFreePath(path string) (DFEntry, error) {
	if path == "" {
		path = "."
	}
	absPath, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return DFEntry{}, err
	}
	return diskFreePathImpl(absPath)
}

func DiskFreeAll() ([]DFEntry, error) {
	return diskFreeAllImpl()
}
