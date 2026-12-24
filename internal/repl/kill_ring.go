package repl

const (
	maxKills     = 32
	maxKillBytes = 1 << 20
)

type killRing struct {
	kills []string
	bytes int
}

func (k *killRing) push(text string) {
	if text == "" {
		return
	}
	k.kills = append(k.kills, text)
	k.bytes += len(text)
	for len(k.kills) > maxKills || (k.bytes > maxKillBytes && len(k.kills) > 1) {
		k.bytes -= len(k.kills[0])
		k.kills = append([]string(nil), k.kills[1:]...)
	}
}

func (k *killRing) latest() string {
	if len(k.kills) == 0 {
		return ""
	}
	return k.kills[len(k.kills)-1]
}

func (k *killRing) back(steps int) string {
	return k.kills[len(k.kills)-1-steps%len(k.kills)]
}
