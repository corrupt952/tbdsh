package formats

import (
	"bytes"
	"math"
	"strconv"
	"strings"
)

func EqualFoldBool(b []byte, target bool) bool {
	if target {
		return len(b) == 4 &&
			(b[0]|0x20) == 't' && (b[1]|0x20) == 'r' &&
			(b[2]|0x20) == 'u' && (b[3]|0x20) == 'e'
	}
	return len(b) == 5 &&
		(b[0]|0x20) == 'f' && (b[1]|0x20) == 'a' &&
		(b[2]|0x20) == 'l' && (b[3]|0x20) == 's' && (b[4]|0x20) == 'e'
}

const (
	maxDigitsWithinInt64    = 18
	maxDigitsExactInFloat64 = 15
)

var pow10Tab = [19]float64{
	1e0, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9,
	1e10, 1e11, 1e12, 1e13, 1e14, 1e15, 1e16, 1e17, 1e18,
}

func ParseInt64(b []byte) (int64, bool) {
	n := len(b)
	if n == 0 {
		return 0, false
	}
	i := 0
	neg := false
	switch b[0] {
	case '-':
		neg = true
		i = 1
	case '+':
		i = 1
	}
	if i >= n {
		return 0, false
	}
	if n-i <= maxDigitsWithinInt64 {
		var v int64
		for ; i < n; i++ {
			d := b[i] - '0'
			if d > 9 {
				return 0, false
			}
			v = v*10 + int64(d)
		}
		if neg {
			return -v, true
		}
		return v, true
	}
	v, err := strconv.ParseInt(string(b), 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func ParseFloat64(b []byte) (float64, bool) {
	n := len(b)
	if n == 0 {
		return 0, false
	}
	i := 0
	neg := false
	switch b[0] {
	case '-':
		neg = true
		i = 1
	case '+':
		i = 1
	}
	if i >= n {
		return 0, false
	}
	var mant uint64
	digits := 0
	dotPos := -1
	simple := true
	for ; i < n; i++ {
		c := b[i]
		if c >= '0' && c <= '9' {
			digits++
			if digits > maxDigitsExactInFloat64 {
				simple = false
				break
			}
			mant = mant*10 + uint64(c-'0')
		} else if c == '.' && dotPos < 0 {
			dotPos = i
		} else {
			simple = false
			break
		}
	}
	if simple && digits > 0 {
		f := float64(mant)
		if dotPos >= 0 {
			frac := n - dotPos - 1
			if frac >= len(pow10Tab) {
				simple = false
			} else if frac > 0 {
				f /= pow10Tab[frac]
			}
		}
		if simple {
			if neg {
				return -f, true
			}
			return f, true
		}
	}
	f, err := strconv.ParseFloat(string(b), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || exceedsInt64(string(b)) {
		return 0, false
	}
	return f, true
}

func exceedsInt64(s string) bool {
	digits := s
	if digits != "" && (digits[0] == '-' || digits[0] == '+') {
		digits = digits[1:]
	}
	if digits == "" || strings.Trim(digits, "0123456789") != "" {
		return false
	}
	_, err := strconv.ParseInt(s, 10, 64)
	return err != nil
}

type Chunk struct {
	Start int
	End   int
}

func SplitNewlineChunks(data []byte, bodyStart int, maxWorkers int) []Chunk {
	bodyLen := len(data) - bodyStart
	if bodyLen <= 0 {
		return nil
	}
	if maxWorkers < 1 {
		maxWorkers = 1
	}
	if bodyLen < 16*1024 || maxWorkers == 1 {
		return []Chunk{{Start: bodyStart, End: len(data)}}
	}
	if maxWorkers > 16 {
		maxWorkers = 16
	}

	step := bodyLen / maxWorkers
	chunks := make([]Chunk, 0, maxWorkers)
	cur := bodyStart
	for w := 0; w < maxWorkers && cur < len(data); w++ {
		if w == maxWorkers-1 {
			chunks = append(chunks, Chunk{Start: cur, End: len(data)})
			break
		}
		target := cur + step
		if target >= len(data) {
			chunks = append(chunks, Chunk{Start: cur, End: len(data)})
			break
		}
		nl := bytes.IndexByte(data[target:], '\n')
		if nl < 0 {
			chunks = append(chunks, Chunk{Start: cur, End: len(data)})
			break
		}
		end := target + nl + 1
		chunks = append(chunks, Chunk{Start: cur, End: end})
		cur = end
	}
	return chunks
}

func ParseDelimitedHeader(data []byte, delim byte) ([]string, int, bool) {
	var line []byte
	rest := trimBOM(data)
	for len(line) == 0 && len(rest) > 0 {
		line, rest = nextLine(rest)
	}
	bodyStart := len(data) - len(rest)
	if len(line) == 0 {
		return nil, 0, false
	}
	var header []string
	start := 0
	for i := 0; i <= len(line); i++ {
		if i == len(line) || line[i] == delim {
			header = append(header, string(line[start:i]))
			start = i + 1
		}
	}
	return header, bodyStart, len(header) > 0
}

func SkipJSONNested(line []byte, start int) (int, bool) {
	n := len(line)
	depth := 0
	inStr := false
	for i := start; i < n; i++ {
		c := line[i]
		if inStr {
			switch c {
			case '\\':
				i++
			case '"':
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth == 0 {
				return i + 1, true
			}
		}
	}
	return 0, false
}
