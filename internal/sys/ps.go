package sys

import "context"

type ProcInfo struct {
	PID       int64
	PPID      int64
	User      string
	State     string
	CPUPct    float64
	RSSBytes  int64
	VMSBytes  int64
	ElapsedNS int64
	Threads   int64
	Command   string
	Args      string
}

func ListProcesses(ctx context.Context) ([]ProcInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return listProcessesImpl(ctx)
}
