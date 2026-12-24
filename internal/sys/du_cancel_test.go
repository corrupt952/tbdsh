package sys

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestDiskUsageCancelUnderLoad(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 40; i++ {
		dir := filepath.Join(root, fmt.Sprintf("d%02d", i))
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		for j := 0; j < 10; j++ {
			p := filepath.Join(dir, fmt.Sprintf("f%02d.txt", j))
			if err := os.WriteFile(p, []byte("hello"), 0644); err != nil {
				t.Fatal(err)
			}
		}
	}

	for iter := 0; iter < 5; iter++ {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := DiskUsage(ctx, root, DUOptions{Workers: 4, MaxDepth: 2})
		if err == nil {
			t.Fatalf("iter %d: expected context canceled error, got nil", iter)
		}
	}
}
