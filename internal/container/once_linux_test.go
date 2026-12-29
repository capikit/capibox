//go:build linux

package container

import (
	"context"
	"strings"
)

// Result is what a container that ran to its end wrote, and how it ended.
type Result struct {
	Stdout, Stderr string
	ExitCode       int
}

// RunOnce runs a container to its end, attached, and removes it.
func (n *Native) RunOnce(ctx context.Context, s Spec) (Result, error) {
	s.Attached = true
	info, err := n.Run(ctx, s)
	if err != nil {
		return Result{}, err
	}
	defer n.Remove(context.WithoutCancel(ctx), info.ID, true)
	var lines []LogLine
	code, err := Follow(ctx, n, info.ID, func(l LogLine) { lines = append(lines, l) })
	out, errs := splitLogs(lines)
	return Result{Stdout: out, Stderr: errs, ExitCode: code}, err
}

// splitLogs puts the lines of each stream together again.
func splitLogs(lines []LogLine) (stdout, stderr string) {
	var o, e strings.Builder
	for _, l := range lines {
		if l.Stream == "stderr" {
			e.WriteString(l.Whole())
		} else {
			o.WriteString(l.Whole())
		}
	}
	return o.String(), e.String()
}
