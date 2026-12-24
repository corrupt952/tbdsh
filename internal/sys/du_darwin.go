//go:build darwin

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
	darwinBulkBufSize = 128 * 1024
	darwinVDIR        = 2
	darwinVLNK        = 5
)

var darwinAttrList = unix.Attrlist{
	Bitmapcount: unix.ATTR_BIT_MAP_COUNT,
	Commonattr: unix.ATTR_CMN_RETURNED_ATTRS |
		unix.ATTR_CMN_NAME |
		unix.ATTR_CMN_DEVID |
		unix.ATTR_CMN_OBJTYPE |
		unix.ATTR_CMN_FILEID,
	Fileattr: unix.ATTR_FILE_LINKCOUNT |
		unix.ATTR_FILE_TOTALSIZE |
		unix.ATTR_FILE_ALLOCSIZE,
}

type bulkEntry struct {
	name          []byte
	dev           uint64
	hasDev        bool
	objType       uint32
	hasObjType    bool
	ino           uint64
	nlink         uint32
	hasLinkCount  bool
	totalSize     int64
	hasTotalSize  bool
	allocSize     int64
	hasAllocSize  bool
	isDir, isLink bool
}

type attrCursor struct {
	entry []byte
	pos   int
	short bool
}

func (c *attrCursor) take(n int) []byte {
	if c.short || c.pos+n > len(c.entry) {
		c.short = true
		return make([]byte, n)
	}
	b := c.entry[c.pos : c.pos+n]
	c.pos += n
	return b
}

func (c *attrCursor) u32() uint32 { return binary.LittleEndian.Uint32(c.take(4)) }

func (c *attrCursor) u64() uint64 { return binary.LittleEndian.Uint64(c.take(8)) }

func (c *attrCursor) reference() []byte {
	start := c.pos
	off := int(int32(c.u32()))
	length := int(c.u32())
	begin := start + off
	if c.short || length <= 0 || begin < 0 || begin+length > len(c.entry) {
		return nil
	}
	raw := c.entry[begin : begin+length]
	if raw[len(raw)-1] == 0 {
		raw = raw[:len(raw)-1]
	}
	return raw
}

func parseBulkEntry(entry []byte) (e bulkEntry, ok bool) {
	c := attrCursor{entry: entry, pos: 4}
	common := c.u32()
	c.u32()
	c.u32()
	file := c.u32()
	c.u32()

	if common&unix.ATTR_CMN_NAME != 0 {
		e.name = c.reference()
	}
	if common&unix.ATTR_CMN_DEVID != 0 {
		e.dev, e.hasDev = uint64(c.u32()), true
	}
	if common&unix.ATTR_CMN_OBJTYPE != 0 {
		e.objType, e.hasObjType = c.u32(), true
	}
	if common&unix.ATTR_CMN_FILEID != 0 {
		e.ino = c.u64()
	}
	e.nlink = 1
	if file&unix.ATTR_FILE_LINKCOUNT != 0 {
		e.nlink, e.hasLinkCount = c.u32(), true
	}
	if file&unix.ATTR_FILE_TOTALSIZE != 0 {
		e.totalSize, e.hasTotalSize = int64(c.u64()), true
	}
	if file&unix.ATTR_FILE_ALLOCSIZE != 0 {
		e.allocSize, e.hasAllocSize = int64(c.u64()), true
	}
	e.isDir = e.hasObjType && e.objType == darwinVDIR
	e.isLink = e.hasObjType && e.objType == darwinVLNK
	return e, !c.short
}

func (e *bulkEntry) needsStat() bool {
	if e.isLink {
		return true
	}
	return !e.isDir && (!e.hasTotalSize || !e.hasAllocSize || e.ino == 0 || !e.hasObjType || !e.hasLinkCount)
}

func (e *bulkEntry) fillFromStat(st *unix.Stat_t) {
	e.dev, e.hasDev = uint64(uint32(st.Dev)), true
	e.ino = st.Ino
	e.nlink = uint32(st.Nlink)
	e.totalSize = st.Size
	e.allocSize = st.Blocks * 512
	e.isDir = st.Mode&unix.S_IFMT == unix.S_IFDIR
}

type darwinScan struct {
	ctx      context.Context
	run      *duRun
	seen     *inodeSet
	dirFD    int
	task     duTask
	totals   duTotals
	children []duTask
}

func (s *darwinScan) excluded(name string) bool {
	return s.run.opts.isExcluded(filepath.Join(s.task.rel, name), name)
}

func (s *darwinScan) count(e bulkEntry) {
	if e.isDir {
		s.totals.dirs++
		s.children = append(s.children, s.task.child(string(e.name), e.dev))
		return
	}
	if e.nlink > 1 && !s.seen.add(e.dev, e.ino) {
		return
	}
	s.totals.addFile(e.allocSize, e.totalSize)
}

func (s *darwinScan) otherDevice(dev uint64) bool {
	return s.run.opts.OneFileSystem && dev != s.run.rootDev
}

func (s *darwinScan) addBulkEntry(raw []byte) {
	e, ok := parseBulkEntry(raw)
	if !ok || len(e.name) == 0 || string(e.name) == "." || string(e.name) == ".." {
		return
	}
	if !e.hasDev {
		e.dev = s.task.dev
	}
	if len(s.run.opts.Exclude) > 0 && s.excluded(string(e.name)) {
		return
	}
	mayBeMountPoint := e.isDir && s.run.opts.OneFileSystem
	if e.needsStat() || mayBeMountPoint {
		var st unix.Stat_t
		if err := unix.Fstatat(s.dirFD, string(e.name), &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return
		}
		e.fillFromStat(&st)
	}
	if s.otherDevice(e.dev) {
		return
	}
	s.count(e)
}

func (s *darwinScan) readBulk(buf []byte) (supported bool) {
	for {
		if err := s.ctx.Err(); err != nil {
			s.run.recordErr(err)
			return true
		}
		n, _, errno := unix.Syscall6(
			unix.SYS_GETATTRLISTBULK, //nolint:staticcheck
			uintptr(s.dirFD),
			uintptr(unsafe.Pointer(&darwinAttrList)),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			uintptr(unix.FSOPT_NOFOLLOW),
			0,
		)
		switch errno {
		case 0:
		case unix.EINTR:
			continue
		case unix.ENOTSUP, unix.ENOSYS, unix.EINVAL:
			return false
		case unix.EACCES, unix.EPERM:
			return true
		default:
			s.run.recordErr(errno)
			return true
		}
		if n == 0 {
			return true
		}

		rest := buf
		for i := 0; i < int(n) && len(rest) >= 4; i++ {
			length := int(binary.LittleEndian.Uint32(rest))
			if length <= 4 || length > len(rest) {
				break
			}
			s.addBulkEntry(rest[:length])
			rest = rest[length:]
		}
	}
}

func (s *darwinScan) readDirents() {
	buf := make([]byte, 32*1024)
	names := make([]string, 0, 128)
	for {
		if err := s.ctx.Err(); err != nil {
			s.run.recordErr(err)
			return
		}
		n, err := unix.ReadDirent(s.dirFD, buf)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if !errors.Is(err, unix.EACCES) && !errors.Is(err, unix.EPERM) {
				s.run.recordErr(err)
			}
			return
		}
		if n <= 0 {
			return
		}
		_, _, names = unix.ParseDirent(buf[:n], -1, names[:0])
		for _, name := range names {
			s.addName(name)
		}
	}
}

func (s *darwinScan) addName(name string) {
	if name == "" || name == "." || name == ".." || s.excluded(name) {
		return
	}
	var st unix.Stat_t
	if err := unix.Fstatat(s.dirFD, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return
	}
	e := bulkEntry{name: []byte(name)}
	e.fillFromStat(&st)
	if s.otherDevice(e.dev) {
		return
	}
	s.count(e)
}

func scanDirDarwin(ctx context.Context, run *duRun, seen *inodeSet, fullPath string, task duTask, buf []byte) []duTask {
	dirFD, err := openDirectory(fullPath)
	if err != nil {
		if !errors.Is(err, unix.EACCES) && !errors.Is(err, unix.EPERM) && !errors.Is(err, unix.ENOENT) {
			run.recordErr(err)
		}
		return nil
	}
	defer unix.Close(dirFD)

	s := &darwinScan{ctx: ctx, run: run, seen: seen, dirFD: dirFD, task: task}
	if !s.readBulk(buf) {
		s.readDirents()
	}
	task.node.duTotals = s.totals
	return s.children
}

func diskUsageImpl(ctx context.Context, absRoot, displayRoot string, opts DUOptions) ([]DUEntry, error) {
	var rootSt unix.Stat_t
	if err := unix.Lstat(absRoot, &rootSt); err != nil {
		return nil, err
	}
	if (rootSt.Mode & unix.S_IFMT) != unix.S_IFDIR {
		return singleFileUsage(displayRoot, rootSt.Blocks*512, rootSt.Size), nil
	}

	run := &duRun{absRoot: absRoot, rootDev: uint64(uint32(rootSt.Dev)), opts: opts}
	seen := &inodeSet{}
	return run.walk(ctx, displayRoot, func() func(string, duTask) []duTask {
		buf := make([]byte, darwinBulkBufSize)
		return func(fullPath string, task duTask) []duTask {
			return scanDirDarwin(ctx, run, seen, fullPath, task, buf)
		}
	})
}
