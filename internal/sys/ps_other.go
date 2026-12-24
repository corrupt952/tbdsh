//go:build !linux && !darwin

package sys

import (
	"context"
	"errors"
)

var errPSUnsupported = errors.New("sys: process listing is not supported on this platform")

func listProcessesImpl(ctx context.Context) ([]ProcInfo, error) {
	return nil, errPSUnsupported
}
