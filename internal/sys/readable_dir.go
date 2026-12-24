package sys

import (
	"errors"
	"io"
	"os"
)

func checkReadableDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Readdirnames(1); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	_, err = os.Lstat(path + string(os.PathSeparator) + ".")
	return err
}
