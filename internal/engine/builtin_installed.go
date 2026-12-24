package engine

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type installedRule func(s *Session, spec *builtinSpec, args []string, input stageInput) bool

func (s *Session) prefersInstalled(spec *builtinSpec, words []string, input stageInput) bool {
	name, args := words[0], words[1:]
	if spec.installed == nil || name != spec.name || input.table != nil || input.builtinsOnly || s.isReadOnly() {
		return false
	}
	if !spec.installed(s, spec, args, input) {
		return false
	}
	_, err := s.lookPath(name)
	return err == nil
}

func whenUnsupported(check func(args []string) error) installedRule {
	return func(_ *Session, spec *builtinSpec, args []string, _ stageInput) bool {
		operands, err := spec.acceptedArguments(spec.name, args)
		if err == nil && check != nil {
			err = check(operands)
		}
		return isUnsupportedUsage(err)
	}
}

func whenNotPiped(_ *Session, _ *builtinSpec, _ []string, input stageInput) bool {
	return !input.piped
}

func whenGivenText(*Session, *builtinSpec, []string, stageInput) bool {
	return true
}

func parses[T any](parse func([]string) (T, error)) func([]string) error {
	return func(args []string) error {
		_, err := parse(args)
		return err
	}
}

type unsupportedUsageError struct {
	message string
}

func (e *unsupportedUsageError) Error() string {
	return e.message
}

func isUnsupportedUsage(err error) bool {
	var flag *unknownFlagError
	var usage *unsupportedUsageError
	return errors.As(err, &flag) || errors.As(err, &usage)
}

func opensOutsideShell(s *Session, _ *builtinSpec, args []string, _ stageInput) bool {
	if len(args) != 1 {
		return len(args) > 1
	}
	target := args[0]
	if looksLikeFlag(target) || strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
		return true
	}
	path := s.resolvePath(target)
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return false
	case info.IsDir():
		return true
	case !info.Mode().IsRegular() || dataFileParsers[strings.ToLower(filepath.Ext(path))] != nil:
		return false
	default:
		return !startsAsText(path)
	}
}

func startsAsText(path string) bool {
	const sniffedBytes = 512
	file, err := os.Open(path)
	if err != nil {
		return true
	}
	defer file.Close()
	head := make([]byte, sniffedBytes)
	n, _ := file.Read(head)
	return strings.HasPrefix(http.DetectContentType(head[:n]), "text/")
}
