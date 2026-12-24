//go:build darwin

package sys

import (
	"sort"

	"golang.org/x/sys/unix"
)

func statfsToDFEntry(st *unix.Statfs_t) DFEntry {
	entry := usageFromBlocks(st.Blocks, st.Bfree, st.Bavail, uint64(st.Bsize))
	entry.Filesystem = unix.ByteSliceToString(st.Mntfromname[:])
	entry.FSType = unix.ByteSliceToString(st.Fstypename[:])
	entry.Mount = unix.ByteSliceToString(st.Mntonname[:])
	return entry
}

func diskFreePathImpl(absPath string) (DFEntry, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(absPath, &st); err != nil {
		return DFEntry{}, err
	}
	return statfsToDFEntry(&st), nil
}

func diskFreeAllImpl() ([]DFEntry, error) {
	count, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil, err
	}
	if count <= 0 {
		return nil, nil
	}
	buf := make([]unix.Statfs_t, count+4)
	n, err := unix.Getfsstat(buf, unix.MNT_NOWAIT)
	if err != nil {
		return nil, err
	}
	entries := make([]DFEntry, 0, n)
	for i := 0; i < n; i++ {
		if buf[i].Blocks == 0 {
			continue
		}
		entries = append(entries, statfsToDFEntry(&buf[i]))
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Mount < entries[j].Mount
	})
	return entries, nil
}
