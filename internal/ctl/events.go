package ctl

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/capikit/capibox/internal/domain"
)

// events asks what happened in the workspace.
func (c *Client) events(ctx context.Context, q url.Values) ([]domain.InfraEvent, error) {
	path := "/infra/events"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out []domain.InfraEvent
	err := c.Do(ctx, "GET", c.ws(path), nil, &out)
	return out, err
}

// age is how long ago a time was, short: 45s, 12m, 3h, 2d.
func age(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", max(int(d.Seconds()), 0))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// eventAge is "5m", or "2m (x7 over 1h)" for a merged event.
func eventAge(e domain.InfraEvent) string {
	if e.Count > 1 {
		return fmt.Sprintf("%s (x%d over %s)", age(e.LastSeen), e.Count, age(e.FirstSeen))
	}
	return age(e.LastSeen)
}

func typeWord(t string) string {
	if t == domain.EventWarning {
		return "Warning"
	}
	return "Normal"
}

// printEvents prints what happened to one resource, the last at the end.
func printEvents(list []domain.InfraEvent) {
	if len(list) == 0 {
		fmt.Println("nothing happened to it lately (events are kept 3 days)")
		return
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].LastSeen.Before(list[j].LastSeen) })
	t := newTable()
	t.head("TYPE", "REASON", "AGE", "MESSAGE")
	for _, e := range list {
		t.row(typeWord(e.Type), e.Reason, eventAge(e), e.Message)
	}
	t.flush()
}

func eventsCmd() *cobra.Command {
	var output, kind string
	var warnings, watch bool
	var limit int
	cmd := &cobra.Command{
		Use:     "events",
		Aliases: []string{"event", "ev"},
		Short:   "What happened to containers, jobs, domains and images: starts, failed checks, updates, runs",
		Long: `Lists what was done or noticed in the workspace, the last at the end: a copy
started, became ready or failed its check, an image was pulled, a run of a job
failed, a certificate was issued. What repeats is one line, and COUNT says how
many times it happened. Events are kept 3 days, at most 100 for each resource.

--watch goes on printing what happens until Ctrl+C.`,
		Example: `  capibox events
  capibox events --warnings
  capibox events --kind container
  capibox events --kind job -w`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			q := url.Values{}
			if kind != "" {
				q.Set("kind", strings.TrimSuffix(strings.ToLower(kind), "s"))
			}
			if warnings {
				q.Set("type", domain.EventWarning)
			}
			if limit > 0 {
				q.Set("limit", fmt.Sprint(limit))
			}
			list, err := c.events(cmd.Context(), q)
			if err != nil {
				return err
			}
			sort.SliceStable(list, func(i, j int) bool { return list[i].LastSeen.Before(list[j].LastSeen) })
			if !watch {
				return render(output, list, func(t *table) {
					eventHead(t)
					for _, e := range list {
						eventRow(t, e)
					}
				})
			}
			return watchEvents(cmd.Context(), c, q, list)
		},
	}
	outputFlag(cmd, &output)
	cmd.Flags().StringVar(&kind, "kind", "", "only container, job, domain or image")
	cmd.Flags().BoolVar(&warnings, "warnings", false, "only warnings")
	cmd.Flags().BoolVarP(&watch, "watch", "w", false, "keep printing new events")
	cmd.Flags().IntVar(&limit, "limit", 0, "how many (default 100, at most 1000)")
	return cmd
}

func eventHead(t *table) { t.head("LAST", "TYPE", "REASON", "OBJECT", "COUNT", "MESSAGE") }

func eventRow(t *table, e domain.InfraEvent) {
	t.row(age(e.LastSeen), typeWord(e.Type), e.Reason, e.Kind+"/"+e.ObjectName, fmt.Sprint(e.Count), e.Message)
}

// watchEvents prints what is known, then polls for events seen since the
// last one printed (an event seen again comes back with its new count).
func watchEvents(ctx context.Context, c *Client, q url.Values, list []domain.InfraEvent) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	t := newTable()
	eventHead(t)
	var since time.Time
	for _, e := range list {
		eventRow(t, e)
		if e.LastSeen.After(since) {
			since = e.LastSeen
		}
	}
	t.flush()
	if since.IsZero() {
		since = time.Now().Add(-time.Second)
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(2 * waitEvery):
		}
		q.Set("since", since.UTC().Format(time.RFC3339Nano))
		more, err := c.events(ctx, q)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		sort.SliceStable(more, func(i, j int) bool { return more[i].LastSeen.Before(more[j].LastSeen) })
		t := newTable()
		for _, e := range more {
			eventRow(t, e)
			if e.LastSeen.After(since) {
				since = e.LastSeen
			}
		}
		t.flush()
	}
}
