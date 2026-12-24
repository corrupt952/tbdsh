//go:build darwin

package sys

import (
	"context"
	"testing"

	"golang.org/x/sys/unix"
)

func TestDiskUsage_OneFileSystemAtMountPoint_SkipsOtherDevice(t *testing.T) {
	var root, dev unix.Stat_t
	if err := unix.Lstat("/", &root); err != nil {
		t.Fatal(err)
	}
	if err := unix.Lstat("/dev", &dev); err != nil || dev.Dev == root.Dev {
		t.Skip("/dev is not a separate file system")
	}
	run := &duRun{absRoot: "/", rootDev: uint64(uint32(root.Dev)), opts: DUOptions{OneFileSystem: true}}
	task := duTask{node: &duNode{path: "/"}, dev: run.rootDev}
	children := scanDirDarwin(context.Background(), run, &inodeSet{}, "/", task, make([]byte, darwinBulkBufSize))
	if len(children) == 0 {
		t.Fatal("no directories found below /")
	}
	for _, child := range children {
		if child.node.path == "/dev" {
			t.Fatalf("/dev is on another device but was descended into")
		}
	}
}
