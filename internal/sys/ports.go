package sys

import "context"

type PortInfo struct {
	Proto      string
	LocalAddr  string
	LocalPort  int64
	RemoteAddr string
	RemotePort int64
	State      string
	PID        int64
	Process    string
	Inode      uint64
}

func ListPorts(ctx context.Context, includeAll bool) ([]PortInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return listPortsImpl(ctx, includeAll)
}
