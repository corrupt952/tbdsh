package table

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

type DisplayUnit uint8

const (
	UnitNone DisplayUnit = iota
	UnitBytes
	UnitDuration
	UnitTimestamp
)

var unitNames = [...]string{UnitNone: "none", UnitBytes: "bytes", UnitDuration: "duration", UnitTimestamp: "timestamp"}

func (u DisplayUnit) valid() bool { return int(u) < len(unitNames) }

func (u DisplayUnit) String() string {
	if !u.valid() {
		return fmt.Sprintf("DisplayUnit(%d)", u)
	}
	return unitNames[u]
}

func (u DisplayUnit) format(v int64) (string, bool) {
	switch u {
	case UnitBytes:
		return FormatBytes(v), true
	case UnitDuration:
		return FormatDuration(v), true
	case UnitTimestamp:
		return FormatTimestamp(v), true
	default:
		return "", false
	}
}

func signAndMagnitude(n int64) (string, uint64) {
	if n < 0 {
		return "-", uint64(-n)
	}
	return "", uint64(n)
}

type quantity struct {
	negative bool
	unsigned string
	number   string
	unit     string
}

func splitQuantity(s string) (quantity, bool) {
	var q quantity
	s = strings.TrimSpace(s)
	if s != "" && (s[0] == '-' || s[0] == '+') {
		q.negative = s[0] == '-'
		s = s[1:]
	}
	i := 0
	hasDigit := false
	hasDot := false
	for i < len(s) {
		c := s[i]
		if c >= '0' && c <= '9' {
			hasDigit = true
		} else if c == '.' && !hasDot {
			hasDot = true
		} else {
			break
		}
		i++
	}
	q.unsigned = s
	q.number = s[:i]
	q.unit = strings.ToLower(strings.TrimSpace(s[i:]))
	return q, hasDigit
}

func (q quantity) scale(mult float64) (int64, bool) {
	val, err := strconv.ParseFloat(q.number, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, false
	}
	v := val * mult
	if q.negative {
		v = -v
	}
	if v >= math.Ldexp(1, 63) || v < math.Ldexp(-1, 63) {
		return 0, false
	}
	return int64(math.Round(v)), true
}

func FormatBytes(n int64) string {
	sign, u := signAndMagnitude(n)
	const unit = 1024.0
	if u < 1024 {
		return fmt.Sprintf("%s%d B", sign, u)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	val := float64(u) / unit
	idx := 0
	for val >= unit && idx < len(units)-1 {
		val /= unit
		idx++
	}
	return fmt.Sprintf("%s%.1f %s", sign, val, units[idx])
}

var byteMultipliers = map[string]float64{
	"": 1, "b": 1,
	"k": 1 << 10, "kib": 1 << 10, "kb": 1e3,
	"m": 1 << 20, "mib": 1 << 20, "mb": 1e6,
	"g": 1 << 30, "gib": 1 << 30, "gb": 1e9,
	"t": 1 << 40, "tib": 1 << 40, "tb": 1e12,
	"p": 1 << 50, "pib": 1 << 50, "pb": 1e15,
}

func ParseByteSize(s string) (int64, bool) {
	q, ok := splitQuantity(s)
	if !ok {
		return 0, false
	}
	mult, ok := byteMultipliers[q.unit]
	if !ok {
		return 0, false
	}
	return q.scale(mult)
}

func FormatDuration(ns int64) string {
	sign, u := signAndMagnitude(ns)
	const (
		us = 1000
		ms = 1000 * us
		s  = 1000 * ms
		m  = 60 * s
		h  = 60 * m
	)
	switch {
	case u < us:
		return fmt.Sprintf("%s%dns", sign, u)
	case u < ms:
		return sign + formatTrimmedFloat(float64(u)/us, 2) + "µs"
	case u < s:
		return sign + formatTrimmedFloat(float64(u)/ms, 2) + "ms"
	case u < m:
		return sign + formatTrimmedFloat(float64(u)/s, 2) + "s"
	case u < h:
		return sign + formatTrimmedFloat(float64(u)/m, 2) + "m"
	default:
		return sign + formatTrimmedFloat(float64(u)/h, 2) + "h"
	}
}

func formatTrimmedFloat(v float64, prec int) string {
	s := strconv.FormatFloat(v, 'f', prec, 64)
	if strings.ContainsRune(s, '.') {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	return s
}

var durationMultipliers = map[string]float64{
	"ns": 1,
	"us": 1e3, "µs": 1e3, "μs": 1e3,
	"ms": 1e6,
	"s":  1e9,
	"m":  60 * 1e9,
	"h":  3600 * 1e9,
	"d":  86400 * 1e9,
}

func ParseDuration(s string) (int64, bool) {
	q, ok := splitQuantity(s)
	if !ok {
		return 0, false
	}
	if mult, ok := durationMultipliers[q.unit]; ok {
		return q.scale(mult)
	}
	d, err := time.ParseDuration(q.unsigned)
	if err != nil {
		return 0, false
	}
	if q.negative {
		d = -d
	}
	return int64(d), true
}

func FormatTimestamp(ns int64) string {
	t := time.Unix(0, ns).UTC()
	if t.Nanosecond() != 0 {
		return t.Format(time.RFC3339Nano)
	}
	return t.Format(time.RFC3339)
}

var timestampLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02 15:04:05",
	"2006-01-02",
}

func ParseTimestamp(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range timestampLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().UnixNano(), true
		}
	}
	return 0, false
}
