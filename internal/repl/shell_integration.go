package repl

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	oscPromptStart  = "\x1b]133;A\x07"
	oscPromptEnd    = "\x1b]133;B\x07"
	oscCommandStart = "\x1b]133;C\x07"
	oscCommandEnd   = "\x1b]133;D;%d\x07"
	oscWorkingDir   = "\x1b]7;%s\x07"
)

func (e *Editor) EmitCommandStart() {
	if e.config.OSCIntegration {
		e.screen.write(oscCommandStart)
	}
}

func (e *Editor) EmitCommandEnd(exitCode int) {
	if e.config.OSCIntegration {
		e.screen.write(fmt.Sprintf(oscCommandEnd, exitCode))
	}
}

func formatWorkingDirMark(cwd string) string {
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	host, _ := os.Hostname()
	path := filepath.ToSlash(cwd)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	location := url.URL{Scheme: "file", Host: dropControlCharacters(host), Path: path}
	return fmt.Sprintf(oscWorkingDir, location.String())
}

func dropControlCharacters(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}
