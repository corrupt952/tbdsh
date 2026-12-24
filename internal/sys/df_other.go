//go:build !linux && !darwin

package sys

import "errors"

var errDFUnsupported = errors.New("sys: disk free is not supported on this platform")

func diskFreePathImpl(absPath string) (DFEntry, error) {
	return DFEntry{}, errDFUnsupported
}

func diskFreeAllImpl() ([]DFEntry, error) {
	return nil, errDFUnsupported
}
