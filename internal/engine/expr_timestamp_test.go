package engine

import (
	"math"
	"testing"
)

func TestAsTimestamp_ExtremeNumbers_KeepTheMinimumAndRejectInfinity(t *testing.T) {
	if ns, ok := asTimestampNS(i64Val(math.MinInt64)); !ok || ns != math.MinInt64 {
		t.Fatalf("asTimestampNS(MinInt64) = (%d, %v)", ns, ok)
	}
	if _, ok := asTimestampNS(f64Val(math.Inf(1))); ok {
		t.Fatalf("+Inf was accepted")
	}
}
