//go:build linux || darwin

package sys

import "sync"

type devIno struct {
	dev uint64
	ino uint64
}

const numInodeShards = 64

type inodeShard struct {
	mu   sync.Mutex
	seen map[devIno]struct{}
}

type inodeSet struct {
	shards [numInodeShards]inodeShard
}

func (s *inodeSet) add(dev, ino uint64) bool {
	if ino == 0 {
		return true
	}
	h := (dev*0x9e3779b97f4a7c15 ^ ino*0xbf58476d1ce4e5b9)
	h ^= h >> 30
	idx := h & (numInodeShards - 1)
	sh := &s.shards[idx]
	sh.mu.Lock()
	if sh.seen == nil {
		sh.seen = make(map[devIno]struct{})
	}
	key := devIno{dev: dev, ino: ino}
	_, exists := sh.seen[key]
	if !exists {
		sh.seen[key] = struct{}{}
	}
	sh.mu.Unlock()
	return !exists
}
