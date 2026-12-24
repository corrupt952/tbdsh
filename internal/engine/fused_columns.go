package engine

type fusedColumns struct {
	names        []string
	index        map[string]int
	discoversNew bool
	expected     int
}

func newFusedColumns(names []string, discoversNew bool) *fusedColumns {
	c := &fusedColumns{index: make(map[string]int, len(names)), discoversNew: discoversNew}
	for _, name := range names {
		if _, known := c.index[name]; !known {
			c.add(name)
		}
	}
	return c
}

func (c *fusedColumns) clone() *fusedColumns {
	return newFusedColumns(c.names, c.discoversNew)
}

func (c *fusedColumns) add(name string) int {
	slot := len(c.names)
	c.index[name] = slot
	c.names = append(c.names, name)
	return slot
}

func (c *fusedColumns) truncate(count int) {
	for _, name := range c.names[count:] {
		delete(c.index, name)
	}
	c.names = c.names[:count]
}

const maxLinearColumns = 8

func (c *fusedColumns) slotOf(name []byte) int {
	if c.expected >= len(c.names) {
		c.expected = 0
	}
	if c.expected < len(c.names) && string(name) == c.names[c.expected] {
		c.expected++
		return c.expected - 1
	}
	slot, known := c.search(name)
	if !known {
		if !c.discoversNew {
			return -1
		}
		slot = c.add(string(name))
	}
	c.expected = slot + 1
	return slot
}

func (c *fusedColumns) search(name []byte) (int, bool) {
	if len(c.names) > maxLinearColumns {
		slot, known := c.index[string(name)]
		return slot, known
	}
	for slot, candidate := range c.names {
		if string(name) == candidate {
			return slot, true
		}
	}
	return 0, false
}
