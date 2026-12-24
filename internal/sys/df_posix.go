//go:build linux || darwin

package sys

func usageFromBlocks(blocks, bfree, bavail, blockSize uint64) DFEntry {
	total := blocks * blockSize
	free := bfree * blockSize
	avail := bavail * blockSize
	var used uint64
	if total >= free {
		used = total - free
	}
	var pct float64
	if used+avail > 0 {
		pct = float64(used) / float64(used+avail) * 100.0
	}
	return DFEntry{
		TotalBytes: int64(total),
		UsedBytes:  int64(used),
		AvailBytes: int64(avail),
		UsePct:     pct,
	}
}
