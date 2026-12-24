//go:build linux

package sys

import (
	"context"
	"encoding/binary"
	"errors"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	linuxDirentBufSize   = 128 * 1024
	linuxSubtreeBufSize  = 64 * 1024
	linuxMaxOpenFDs      = 64
	linuxDirentReclenOff = int(unsafe.Offsetof(unix.Dirent{}.Reclen))
	linuxDirentNameOff   = int(unsafe.Offsetof(unix.Dirent{}.Name))
)

type linuxDUWorker struct {
	ctx      context.Context
	run      *duRun
	seen     *inodeSet
	buf      []byte
	dfsBufs  [][]byte
	dfsNames [][]byte
	basePath string
}

func (w *linuxDUWorker) getDFSBuf(depth int) []byte {
	for len(w.dfsBufs) <= depth {
		w.dfsBufs = append(w.dfsBufs, nil)
	}
	if w.dfsBufs[depth] == nil {
		w.dfsBufs[depth] = make([]byte, linuxSubtreeBufSize)
	}
	return w.dfsBufs[depth]
}

func (w *linuxDUWorker) setDFSName(depth int, name []byte) {
	for len(w.dfsNames) <= depth {
		w.dfsNames = append(w.dfsNames, nil)
	}
	w.dfsNames[depth] = name
}

func (w *linuxDUWorker) subtreePath(depth int) string {
	parts := make([]string, 0, depth+2)
	parts = append(parts, w.basePath)
	for i := 0; i <= depth; i++ {
		parts = append(parts, string(w.dfsNames[i]))
	}
	return filepath.Join(parts...)
}

type direntReader struct {
	fd   int
	buf  []byte
	rest []byte
}

func (r *direntReader) next(w *linuxDUWorker) ([]byte, bool) {
	for {
		if name, rest, ok := nextDirentName(r.rest); ok {
			r.rest = rest
			return name, true
		}
		if err := w.ctx.Err(); err != nil {
			w.run.recordErr(err)
			return nil, false
		}
		n, err := unix.ReadDirent(r.fd, r.buf)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if !errors.Is(err, unix.EACCES) && !errors.Is(err, unix.EPERM) {
				w.run.recordErr(err)
			}
			return nil, false
		}
		if n <= 0 {
			return nil, false
		}
		r.rest = r.buf[:n]
	}
}

func nextDirentName(buf []byte) (name, rest []byte, ok bool) {
	for len(buf) > linuxDirentNameOff {
		reclen := int(binary.LittleEndian.Uint16(buf[linuxDirentReclenOff:]))
		if reclen <= linuxDirentNameOff || reclen > len(buf) {
			break
		}
		field := buf[linuxDirentNameOff:reclen]
		buf = buf[reclen:]

		n := 0
		for n < len(field) && field[n] != 0 {
			n++
		}
		if n == 0 || n == len(field) {
			continue
		}
		if field[0] == '.' && (n == 1 || (n == 2 && field[1] == '.')) {
			continue
		}
		return field[:n], buf, true
	}
	return nil, nil, false
}

func statAtWithoutAlloc(dirFD int, namePtr *byte, st *unix.Stat_t) unix.Errno {
	_, _, errno := unix.Syscall6(
		unix.SYS_NEWFSTATAT,
		uintptr(dirFD),
		uintptr(unsafe.Pointer(namePtr)),
		uintptr(unsafe.Pointer(st)),
		uintptr(unix.AT_SYMLINK_NOFOLLOW),
		0,
		0,
	)
	return errno
}

func openDirAtWithoutAlloc(parentFD int, namePtr *byte) (int, error) {
	fd, _, errno := unix.Syscall6(
		unix.SYS_OPENAT,
		uintptr(parentFD),
		uintptr(unsafe.Pointer(namePtr)),
		uintptr(unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC),
		0,
		0,
		0,
	)
	if errno != 0 {
		return -1, errno
	}
	return int(fd), nil
}

func (w *linuxDUWorker) recordOpenErr(err error) {
	if !errors.Is(err, unix.EACCES) && !errors.Is(err, unix.EPERM) && !errors.Is(err, unix.ENOENT) {
		w.run.recordErr(err)
	}
}

func (w *linuxDUWorker) openDir(path string) (int, bool) {
	fd, err := openDirectory(path)
	if err != nil {
		w.recordOpenErr(err)
		return -1, false
	}
	return fd, true
}

func (w *linuxDUWorker) statEntry(dirFD int, name []byte, parentRel string, st *unix.Stat_t) (rel string, ok bool) {
	opts := &w.run.opts
	if len(opts.Exclude) > 0 {
		s := string(name)
		rel = filepath.Join(parentRel, s)
		if opts.isExcluded(rel, s) {
			return "", false
		}
	}
	if statAtWithoutAlloc(dirFD, &name[0], st) != 0 {
		return "", false
	}
	if opts.OneFileSystem && uint64(st.Dev) != w.run.rootDev {
		return "", false
	}
	return rel, true
}

func (w *linuxDUWorker) countFile(totals *duTotals, st *unix.Stat_t) {
	if st.Nlink > 1 && !w.seen.add(uint64(st.Dev), uint64(st.Ino)) {
		return
	}
	totals.addFile(st.Blocks*512, st.Size)
}

func diskUsageImpl(ctx context.Context, absRoot, displayRoot string, opts DUOptions) ([]DUEntry, error) {
	var rootSt unix.Stat_t
	if err := unix.Fstatat(unix.AT_FDCWD, absRoot, &rootSt, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return nil, err
	}
	if (rootSt.Mode & unix.S_IFMT) != unix.S_IFDIR {
		return singleFileUsage(displayRoot, rootSt.Blocks*512, rootSt.Size), nil
	}

	run := &duRun{absRoot: absRoot, rootDev: uint64(rootSt.Dev), opts: opts}
	seen := &inodeSet{}
	return run.walk(ctx, displayRoot, func() func(string, duTask) []duTask {
		w := &linuxDUWorker{ctx: ctx, run: run, seen: seen, buf: make([]byte, linuxDirentBufSize)}
		return w.scanDir
	})
}

func (w *linuxDUWorker) scanDir(fullPath string, task duTask) []duTask {
	dirFD, ok := w.openDir(fullPath)
	if !ok {
		return nil
	}
	defer unix.Close(dirFD)

	opts := &w.run.opts
	useDFS := (opts.Summarize && task.node.depth >= 2) || (opts.MaxDepth > 0 && task.node.depth >= opts.MaxDepth)
	w.basePath = fullPath

	var totals duTotals
	var children []duTask
	r := direntReader{fd: dirFD, buf: w.buf}
	for name, ok := r.next(w); ok; name, ok = r.next(w) {
		var st unix.Stat_t
		rel, ok := w.statEntry(dirFD, name, task.rel, &st)
		if !ok {
			continue
		}
		if (st.Mode & unix.S_IFMT) != unix.S_IFDIR {
			w.countFile(&totals, &st)
			continue
		}
		totals.dirs++
		if useDFS {
			totals.add(w.scanSubtree(dirFD, name, rel, 0))
			continue
		}
		children = append(children, task.child(string(name), uint64(st.Dev)))
	}

	task.node.duTotals = totals
	return children
}

func (w *linuxDUWorker) scanSubtree(parentFD int, name []byte, rel string, depth int) (totals duTotals) {
	w.setDFSName(depth, name)
	if depth >= linuxMaxOpenFDs {
		return w.scanSubtreeByPath(w.subtreePath(depth), rel, w.getDFSBuf(depth))
	}

	dirFD, err := openDirAtWithoutAlloc(parentFD, &name[0])
	if err != nil {
		if errors.Is(err, unix.EMFILE) || errors.Is(err, unix.ENFILE) {
			return w.scanSubtreeByPath(w.subtreePath(depth), rel, w.getDFSBuf(depth))
		}
		w.recordOpenErr(err)
		return totals
	}
	defer unix.Close(dirFD)

	r := direntReader{fd: dirFD, buf: w.getDFSBuf(depth)}
	for child, ok := r.next(w); ok; child, ok = r.next(w) {
		var st unix.Stat_t
		childRel, ok := w.statEntry(dirFD, child, rel, &st)
		if !ok {
			continue
		}
		if (st.Mode & unix.S_IFMT) != unix.S_IFDIR {
			w.countFile(&totals, &st)
			continue
		}
		totals.dirs++
		totals.add(w.scanSubtree(dirFD, child, childRel, depth+1))
	}
	return totals
}

func (w *linuxDUWorker) scanSubtreeByPath(fullPath, rel string, buf []byte) (totals duTotals) {
	dirFD, ok := w.openDir(fullPath)
	if !ok {
		return totals
	}

	type subDir struct {
		path string
		rel  string
	}
	var subDirs []subDir

	r := direntReader{fd: dirFD, buf: buf}
	for name, ok := r.next(w); ok; name, ok = r.next(w) {
		var st unix.Stat_t
		childRel, ok := w.statEntry(dirFD, name, rel, &st)
		if !ok {
			continue
		}
		if (st.Mode & unix.S_IFMT) != unix.S_IFDIR {
			w.countFile(&totals, &st)
			continue
		}
		totals.dirs++
		subDirs = append(subDirs, subDir{path: filepath.Join(fullPath, string(name)), rel: childRel})
	}
	unix.Close(dirFD)

	for _, sd := range subDirs {
		if err := w.ctx.Err(); err != nil {
			w.run.recordErr(err)
			break
		}
		totals.add(w.scanSubtreeByPath(sd.path, sd.rel, buf))
	}
	return totals
}
