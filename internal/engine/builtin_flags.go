package engine

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

type unknownFlagError struct {
	command string
	flag    string
	note    string
}

func (e *unknownFlagError) Error() string {
	message := fmt.Sprintf("%s: unknown flag %q", e.command, e.flag)
	if e.note != "" {
		message += " (" + e.note + ")"
	}
	return message
}

func failureCode(err error) int {
	var unknown *unknownFlagError
	if errors.As(err, &unknown) {
		return 2
	}
	return errCode(err)
}

func reportFailure(stderr io.Writer, err error) int {
	if err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
	}
	return failureCode(err)
}

type flagStyle uint8

const (
	listedFlags flagStyle = iota
	parsedFlags
	rawArguments
)

type flagRule struct {
	style    flagStyle
	accepted []string
}

var (
	parsesFlags       = flagRule{style: parsedFlags}
	takesRawArguments = flagRule{style: rawArguments}
)

func acceptsFlags(names ...string) flagRule {
	return flagRule{style: listedFlags, accepted: names}
}

func (f flagRule) apply(command string, args []string) (operands []string, err error) {
	if f.style != listedFlags {
		return args, nil
	}
	known := nameSet(f.accepted...)
	for i, arg := range args {
		if arg == "--" {
			return append(append([]string(nil), args[:i]...), args[i+1:]...), nil
		}
		if looksLikeFlag(arg) && !known[arg] {
			return nil, &unknownFlagError{command: command, flag: arg}
		}
	}
	return args, nil
}

func looksLikeFlag(arg string) bool {
	if len(arg) < 2 || arg[0] != '-' {
		return false
	}
	_, err := strconv.Atoi(arg)
	return err != nil
}

func withoutLeadingFlags(command string, args []string) ([]string, error) {
	flags := newFlagSet(command)
	flags.stopAtOperand = true
	return flags.parse(args)
}

func splitSubcommand(command string, args []string) (action string, operands []string, err error) {
	words, err := withoutLeadingFlags(command, args)
	if err != nil || len(words) == 0 {
		return "", nil, err
	}
	operands, err = withoutLeadingFlags(command+" "+words[0], words[1:])
	return words[0], operands, err
}

type flagHandler struct {
	takesValue  bool
	acceptsNext func(string) bool
	apply       func(value string) error
}

type flagSet struct {
	command       string
	handlers      map[string]flagHandler
	stopAtOperand bool
	onUnknown     func(flag string) error
}

func newFlagSet(command string) *flagSet {
	return &flagSet{
		command:  command,
		handlers: make(map[string]flagHandler),
		onUnknown: func(flag string) error {
			return &unknownFlagError{command: command, flag: flag}
		},
	}
}

func (f *flagSet) handle(handler flagHandler, names []string) {
	for _, name := range names {
		f.handlers[name] = handler
	}
}

func (f *flagSet) call(action func(), names ...string) {
	f.handle(flagHandler{apply: func(string) error {
		action()
		return nil
	}}, names)
}

func (f *flagSet) toggle(target *bool, names ...string) {
	f.call(func() { *target = true }, names...)
}

func (f *flagSet) withoutEffect(names ...string) {
	f.call(func() {}, names...)
}

func (f *flagSet) value(apply func(string) error, names ...string) {
	f.handle(flagHandler{takesValue: true, apply: apply}, names)
}

func (f *flagSet) text(target *string, names ...string) {
	f.value(func(raw string) error {
		*target = raw
		return nil
	}, names...)
}

func (f *flagSet) integer(target *int, min int, names ...string) {
	f.value(func(raw string) error {
		n, err := strconv.Atoi(raw)
		if err != nil || n < min {
			return fmt.Errorf("%s: invalid %s %q", f.command, names[len(names)-1], raw)
		}
		*target = n
		return nil
	}, names...)
}

func (f *flagSet) duration(target *time.Duration, min time.Duration, names ...string) {
	f.value(func(raw string) error {
		d, err := parseSecondsOrDuration(raw)
		if err != nil || d < min {
			return fmt.Errorf("%s: invalid %s %q", f.command, names[len(names)-1], raw)
		}
		*target = d
		return nil
	}, names...)
}

func parseSecondsOrDuration(raw string) (time.Duration, error) {
	if _, err := strconv.ParseFloat(raw, 64); err == nil {
		raw += "s"
	}
	return time.ParseDuration(raw)
}

func (f *flagSet) parse(args []string) (operands []string, err error) {
	for len(args) > 0 {
		arg := args[0]
		if arg == "--" {
			return append(operands, args[1:]...), nil
		}
		if len(arg) < 2 || arg[0] != '-' {
			if f.stopAtOperand {
				return append(operands, args...), nil
			}
			operands = append(operands, arg)
			args = args[1:]
			continue
		}
		if args, err = f.applyFlag(arg, args[1:]); err != nil {
			return nil, err
		}
	}
	return operands, nil
}

func (f *flagSet) applyFlag(arg string, following []string) (rest []string, err error) {
	name, inline, hasInline := strings.Cut(arg, "=")
	handler, known := f.handlers[name]
	switch {
	case known && !hasInline:
		return f.applyNamed(name, handler, following)
	case known && (handler.takesValue || handler.acceptsNext != nil):
		return following, handler.apply(inline)
	case known || arg[1] == '-':
		return following, f.onUnknown(arg)
	default:
		return f.applyCluster(arg, following)
	}
}

func (f *flagSet) applyNamed(name string, handler flagHandler, following []string) (rest []string, err error) {
	if handler.takesValue && len(following) == 0 {
		return nil, fmt.Errorf("%s: %s requires a value", f.command, name)
	}
	if handler.takesValue || (handler.acceptsNext != nil && len(following) > 0 && handler.acceptsNext(following[0])) {
		return following[1:], handler.apply(following[0])
	}
	return following, handler.apply("")
}

func (f *flagSet) applyCluster(cluster string, following []string) (rest []string, err error) {
	letters := []rune(cluster[1:])
	for i, letter := range letters {
		name := "-" + string(letter)
		handler, known := f.handlers[name]
		switch {
		case !known:
			err = f.onUnknown(name)
		case i == len(letters)-1:
			following, err = f.applyNamed(name, handler, following)
		case handler.takesValue:
			err = &unknownFlagError{command: f.command, flag: cluster, note: name + " takes a value and must come last"}
		default:
			err = handler.apply("")
		}
		if err != nil {
			return nil, err
		}
	}
	return following, nil
}
