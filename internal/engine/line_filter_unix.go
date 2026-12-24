//go:build unix

package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func (s *Session) startFilters(ctx context.Context, group *processGroup, filters []lineFilter, upstream *os.File, std stdio, endsPipeline bool) (*os.File, error) {
	for i, filter := range filters {
		isLast := endsPipeline && i == len(filters)-1
		filterStd := stdio{in: upstream, out: std.out, err: std.err}
		var downstream, output *os.File
		if !isLast {
			var err error
			if downstream, output, err = os.Pipe(); err != nil {
				return upstream, err
			}
			filterStd.out = output
		}
		redirected, err := s.openRedirects(ctx, filter.redirects, filterStd, nil)
		if err != nil {
			closeFiles(downstream, output)
			return upstream, err
		}
		group.redirected = append(group.redirected, redirected)
		if isLast {
			group.lastFilter = &builtinResult{}
		}
		group.filters.Add(1)
		go group.runFilter(filter, redirected.stdio, upstream, output, isLast)
		upstream = downstream
	}
	return upstream, nil
}

func (g *processGroup) runFilter(filter lineFilter, std stdio, upstream, output *os.File, isLast bool) {
	defer g.filters.Done()
	res, readAll := filter.run(std.in, std.out)
	closeFiles(upstream, output)
	if !isLast {
		reportFilterError(std.err, res.err)
		return
	}
	*g.lastFilter = res
	if !readAll {
		go g.endUnlessReleased()
	}
}

func reportFilterError(stderr io.Writer, err error) {
	if err != nil {
		fmt.Fprintf(stderr, "tbdsh: %v\n", err)
	}
}

func (g *processGroup) endUnlessReleased() {
	g.signalUntil(g.released)
}

func (g *processGroup) signalUntil(ended <-chan struct{}) {
	wait := 50 * time.Millisecond
	for _, signal := range []unix.Signal{unix.SIGPIPE, unix.SIGTERM, unix.SIGKILL} {
		select {
		case <-ended:
			return
		case <-time.After(wait):
			g.kill(signal)
			wait = 100 * time.Millisecond
		}
	}
}

func (g *processGroup) closeAfterFilters(write *os.File) {
	if g.lastFilter == nil {
		closeFiles(write)
		return
	}
	go func() {
		g.filters.Wait()
		closeFiles(write)
	}()
}

type pipedProducer struct {
	*os.File
	group  *processGroup
	stop   func()
	exited chan struct{}
	signal unix.Signal
}

func (s *Session) startProducer(ctx context.Context, commands []externalCommand, std stdio) (rowProducer, error) {
	read, write, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	std.out = write
	group, _, err := s.startProcesses(ctx, commands, std, s.opts.Interactive)
	if err != nil {
		closeFiles(read, write)
		return nil, err
	}
	group.closeAfterFilters(write)
	p := &pipedProducer{File: read, group: group, stop: group.interruptOnCancel(ctx), exited: make(chan struct{})}
	go p.waitForExit()
	return p, nil
}

func (p *pipedProducer) waitForExit() {
	defer close(p.exited)
	for {
		res, err := p.group.waitUntilExitOrStop()
		if err == nil && res.Stopped {
			p.group.kill(unix.SIGCONT)
			continue
		}
		if res.Signaled {
			p.signal = res.Signal
		}
		return
	}
}

func (p *pipedProducer) finish(readAll bool) (interrupted bool, err error) {
	closeFiles(p.File)
	if !readAll {
		p.group.signalUntil(p.exited)
	}
	<-p.exited
	p.stop()
	p.group.restoreTerminal()
	return p.signal == unix.SIGINT, p.group.release()
}
