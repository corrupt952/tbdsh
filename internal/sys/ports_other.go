//go:build !linux && !darwin

package sys

import (
	"context"
	"errors"
)

var errPortsUnsupported = errors.New("sys: port listing is not supported on this platform")

func listPortsImpl(ctx context.Context, includeAll bool) ([]PortInfo, error) {
	return nil, errPortsUnsupported
}
