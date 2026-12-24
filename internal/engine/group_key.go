package engine

import (
	"encoding/binary"
	"math"

	"github.com/corrupt952/tbdsh/internal/table"
)

type groupKeyKind uint8

const (
	encodedKey groupKeyKind = iota
	intKey
	textKey
)

type groupKey struct {
	kind  groupKeyKind
	i64   int64
	bytes []byte
}

type groupIndex struct {
	ints    map[int64]int32
	texts   map[string]int32
	encoded map[string]int32
}

func newGroupIndex() groupIndex {
	return groupIndex{
		ints:    make(map[int64]int32),
		texts:   make(map[string]int32),
		encoded: make(map[string]int32),
	}
}

func (x *groupIndex) find(key groupKey) (int32, bool) {
	var group int32
	var known bool
	switch key.kind {
	case intKey:
		group, known = x.ints[key.i64]
	case textKey:
		group, known = x.texts[string(key.bytes)]
	default:
		group, known = x.encoded[string(key.bytes)]
	}
	return group, known
}

func (x *groupIndex) add(key groupKey, group int32) {
	switch key.kind {
	case intKey:
		x.ints[key.i64] = group
	case textKey:
		x.texts[string(key.bytes)] = group
	default:
		x.encoded[string(key.bytes)] = group
	}
}

const (
	nullKeyTag  = 1
	valueKeyTag = 2
)

func appendNullKey(key []byte) []byte {
	return append(key, nullKeyTag)
}

func appendIntKey(key []byte, v int64) []byte {
	return binary.LittleEndian.AppendUint64(append(key, valueKeyTag), uint64(v))
}

func appendFloatKey(key []byte, v float64) []byte {
	if math.IsNaN(v) {
		v = math.NaN()
	}
	return binary.LittleEndian.AppendUint64(append(key, valueKeyTag), math.Float64bits(v))
}

func appendBoolKey(key []byte, v bool) []byte {
	if v {
		return append(key, valueKeyTag, 1)
	}
	return append(key, valueKeyTag, 0)
}

func appendTextKey(key, text []byte) []byte {
	key = binary.AppendUvarint(append(key, valueKeyTag), uint64(len(text)))
	return append(key, text...)
}

type rowKeys struct {
	cols []*table.Column
	buf  []byte
}

func (k *rowKeys) at(row int) groupKey {
	if len(k.cols) == 1 && !k.cols[0].IsNull(row) {
		switch c := k.cols[0]; c.Type {
		case table.ColI64:
			return groupKey{kind: intKey, i64: c.I64[row]}
		case table.ColStr:
			return groupKey{kind: textKey, bytes: c.StrData[c.StrOff[row]:c.StrOff[row+1]]}
		}
	}
	key := k.buf[:0]
	for _, c := range k.cols {
		if c.IsNull(row) {
			key = appendNullKey(key)
			continue
		}
		switch c.Type {
		case table.ColI64:
			key = appendIntKey(key, c.I64[row])
		case table.ColF64:
			key = appendFloatKey(key, c.F64[row])
		case table.ColBool:
			key = appendBoolKey(key, c.Bool[row])
		case table.ColStr:
			key = appendTextKey(key, c.StrData[c.StrOff[row]:c.StrOff[row+1]])
		}
	}
	k.buf = key
	return groupKey{bytes: key}
}
