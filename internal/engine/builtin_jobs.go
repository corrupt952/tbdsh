package engine

import "context"

var jobBuiltins = []builtinSpec{
	{
		name:     "jobs",
		category: categoryShell,
		summary:  "list background jobs",
		readOnly: readOnlyAllowed,
		operands: atMost(0),
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinJobs(call.stdout))
		},
	},
	{
		name:     "fg",
		category: categoryShell,
		summary:  "resume a job in the foreground",
		readOnly: readOnlyBlocked,
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinFg(call.args, call.stdout, call.stderr))
		},
	},
	{
		name:     "bg",
		category: categoryShell,
		summary:  "resume a job in the background",
		readOnly: readOnlyBlocked,
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinBg(call.args, call.stderr))
		},
	},
	{
		name:     "wait",
		category: categoryShell,
		summary:  "wait for background jobs",
		readOnly: readOnlyAllowed,
		run: func(ctx context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinWait(ctx, call.args, call.stderr))
		},
	},
	{
		name:      "kill",
		category:  categoryShell,
		summary:   "send a signal to a process or job",
		installed: whenUnsupported(parses(parseKillArgs)),
		flags:     takesRawArguments,
		readOnly:  readOnlyBlocked,
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinKill(call.args, call.stderr))
		},
	},
	{
		name:     "disown",
		category: categoryShell,
		summary:  "stop tracking a job",
		flags:    acceptsFlags("-a"),
		readOnly: readOnlyBlocked,
		run: func(_ context.Context, s *Session, call builtinCall) builtinResult {
			return exitStatus(s.builtinDisown(call.args, call.stderr))
		},
	},
}
