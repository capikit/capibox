package workload

import (
	"context"
	"errors"
	"sort"

	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/orchestrator"
)

// UsageReport is what a workspace's running containers use now: each copy,
// and the copies of each container summed.
type UsageReport struct {
	// Available is false when the engine cannot measure containers (the
	// built-in engine without a delegated cgroup); Note says why.
	Available   bool              `json:"available"`
	Note        string            `json:"note,omitempty"`
	Containers  []container.Usage `json:"containers"`
	ByContainer []Total           `json:"byContainer"`
}

// Total sums the measured copies of a container.
type Total struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Copies      int     `json:"copies"` // copies measured
	CPUPercent  float64 `json:"cpuPercent"`
	MemoryBytes int64   `json:"memoryBytes"`
	// MemoryLimitBytes sums the copies' limits; 0 when any has none.
	MemoryLimitBytes int64 `json:"memoryLimitBytes,omitempty"`
}

// The fixed notes of an unavailable report, translated by the interface by
// their text (lib/i18n/dict.ts): change them there too.
const (
	noteNoContainers = "containers are unavailable on this server"
	noteNoUsage      = "this server cannot measure its containers: capibox was started by hand, among other programs (as a service it can: sudo capibox local install)"
)

// Usage measures the workspace's running containers.
func (m *Desk) Usage(ctx context.Context, ws string) (UsageReport, error) {
	rep := UsageReport{Containers: []container.Usage{}, ByContainer: []Total{}}
	if m.engine == nil {
		rep.Note = noteNoContainers
		return rep, nil
	}
	ur, ok := m.engine.(container.UsageReader)
	if !ok {
		rep.Note = noteNoUsage
		return rep, nil
	}
	list, err := m.engine.List(ctx, map[string]string{container.LabelManaged: "true", container.LabelWorkspace: ws}, false)
	if err != nil {
		return rep, err
	}
	ids := make([]string, 0, len(list))
	owner := map[string]string{}
	for _, c := range list {
		ids = append(ids, c.ID)
		owner[c.ID] = c.Labels[orchestrator.LabelService]
	}
	usage, err := ur.Usage(ctx, ids)
	if errors.Is(err, container.ErrUsageUnavailable) {
		rep.Note = noteNoUsage
		return rep, nil
	}
	if err != nil {
		return rep, err
	}
	rep.Available, rep.Containers = true, usage
	if usage == nil {
		rep.Containers = []container.Usage{}
	}
	names := map[string]string{}
	if svcs, err := m.store.Services(ctx, ws, ""); err == nil {
		for _, s := range svcs {
			names[s.ID] = s.Name
		}
	}
	rep.ByContainer = sumByContainer(usage, owner, names)
	return rep, nil
}

// sumByContainer adds up the copies of each container.
func sumByContainer(usage []container.Usage, owner, names map[string]string) []Total {
	sums := map[string]*Total{}
	unlimited := map[string]bool{}
	for _, u := range usage {
		id := owner[u.ID]
		if id == "" || names[id] == "" {
			continue
		}
		a := sums[id]
		if a == nil {
			a = &Total{ID: id, Name: names[id]}
			sums[id] = a
		}
		a.Copies++
		a.CPUPercent += u.CPUPercent
		a.MemoryBytes += u.MemoryBytes
		if u.MemoryLimitBytes == 0 {
			unlimited[id] = true
		}
		a.MemoryLimitBytes += u.MemoryLimitBytes
	}
	out := make([]Total, 0, len(sums))
	for id, a := range sums {
		if unlimited[id] {
			a.MemoryLimitBytes = 0
		}
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
