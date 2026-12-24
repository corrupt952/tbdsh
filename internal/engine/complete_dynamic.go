package engine

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/corrupt952/tbdsh/internal/repl"
)

type dynamicCompProto uint8

const (
	dynProtoNone dynamicCompProto = iota
	dynProtoCobra
	dynProtoClap
)

func (p dynamicCompProto) String() string {
	switch p {
	case dynProtoCobra:
		return "cobra"
	case dynProtoClap:
		return "clap"
	default:
		return "none"
	}
}

var dynCompTimeout = 200 * time.Millisecond

const (
	dynCompMaxBytes = 256 * 1024
	maxDynHintRunes = 60
)

const (
	cobraDirectiveError      = 1 << 0
	cobraDirectiveNoFileComp = 1 << 2
	cobraDirectiveFilterDirs = 1 << 4
)

var cobraCommandsSafeToQuery = nameSet(
	"act", "argocd", "atlas", "buf", "chezmoi", "cilium", "cloudflared", "colima", "cosign", "crane",
	"dagger", "devbox", "docker", "doctl", "eksctl", "flux", "fly", "flyctl", "gh", "glab",
	"goreleaser", "grype", "helm", "hugo", "istioctl", "k9s", "kind", "ko", "kubectl", "kustomize",
	"limactl", "minikube", "nats", "nerdctl", "oras", "podman", "skaffold", "stern", "stripe", "supabase",
	"syft", "tailscale", "talosctl", "temporal", "tilt", "trivy", "velero", "yq",
)

var clapCommandsSafeToQuery = nameSet(
	"atuin", "bat", "cargo", "dust", "eza", "fd", "hyperfine", "jj", "just", "mise",
	"oxlint", "pixi", "procs", "rg", "ruff", "rustup", "taplo", "typst", "uv", "zellij",
	"zoxide",
)

func nameSet(names ...string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[name] = true
	}
	return set
}

func (s *Session) dynamicProtoFor(command string) dynamicCompProto {
	s.mu.Lock()
	proto, registered := s.dynamicCompProtos[command]
	s.mu.Unlock()
	switch {
	case registered:
		return proto
	case cobraCommandsSafeToQuery[command]:
		return dynProtoCobra
	case clapCommandsSafeToQuery[command]:
		return dynProtoClap
	default:
		return dynProtoNone
	}
}

func (s *Session) completeDynamic(command string, args []string, word string) (cands []repl.Candidate, handled bool) {
	if namesPath(command) || s.isReadOnly() || s.getEnv("TBDSH_DYNAMIC_COMPLETE") == "0" {
		return nil, false
	}
	proto := s.dynamicProtoFor(command)
	if proto == dynProtoNone {
		return nil, false
	}
	binPath, err := s.lookPath(command)
	if err != nil {
		return nil, false
	}
	if proto == dynProtoClap {
		return s.askClap(binPath, command, args, word)
	}
	cands, directive, ok := s.askCobra(binPath, args, word)
	switch {
	case !ok:
		return nil, false
	case len(cands) > 0:
		return cands, true
	case directive&cobraDirectiveFilterDirs != 0:
		return s.completePaths(word, true), true
	default:
		return nil, directive&cobraDirectiveNoFileComp != 0 && len(args) > 0
	}
}

func (s *Session) askCompleter(binPath string, args, extraEnv []string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), dynCompTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Dir = s.Cwd()
	cmd.Env = append(s.buildChildEnv(nil, ctx), extraEnv...)
	out, err := outputUntilDone(ctx, cmd, stdoutOnly, dynCompMaxBytes)
	return out, err == nil
}

func (s *Session) askCobra(binPath string, args []string, word string) ([]repl.Candidate, int, bool) {
	query := append([]string{"__complete"}, args...)
	out, ok := s.askCompleter(binPath, append(query, word), nil)
	if !ok {
		return nil, 0, false
	}
	return parseCobraOutput(out)
}

func (s *Session) askClap(binPath, command string, args []string, word string) ([]repl.Candidate, bool) {
	query := append([]string{"--", command}, args...)
	out, ok := s.askCompleter(binPath, append(query, word), []string{
		"COMPLETE=fish",
		"_CLAP_COMPLETE_INDEX=" + strconv.Itoa(len(args)+1),
		"_CLAP_COMPLETE_SPACE=false",
		"_CLAP_IFS=\n",
	})
	if !ok {
		return nil, false
	}
	return parseClapOutput(out, word)
}

func parseCobraOutput(out string) ([]repl.Candidate, int, bool) {
	out = strings.TrimRight(out, "\r\n")
	lastLine := out[strings.LastIndexByte(out, '\n')+1:]
	if !strings.HasPrefix(lastLine, ":") {
		return nil, 0, false
	}
	directive, err := strconv.Atoi(strings.TrimSpace(lastLine[1:]))
	if err != nil {
		return nil, 0, false
	}
	if directive&cobraDirectiveError != 0 {
		return nil, directive, false
	}
	return describedCandidates(strings.TrimSuffix(out, lastLine), ""), directive, true
}

func parseClapOutput(out, word string) ([]repl.Candidate, bool) {
	cands := describedCandidates(out, word)
	return cands, len(cands) > 0
}

func describedCandidates(out, prefix string) []repl.Candidate {
	set := newCandidateSet(prefix)
	for _, line := range strings.Split(out, "\n") {
		value, description, _ := strings.Cut(strings.TrimRight(line, "\r"), "\t")
		if value != "" {
			set.add(value, shortHint(description, maxDynHintRunes))
		}
	}
	return set.cands
}
