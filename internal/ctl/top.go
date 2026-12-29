package ctl

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
)

// usageReport is GET /infra/usage.
type usageReport struct {
	Available  bool   `json:"available"`
	Note       string `json:"note"`
	Containers []struct {
		ID               string  `json:"id"`
		Name             string  `json:"name"`
		CPUPercent       float64 `json:"cpuPercent"`
		MemoryBytes      int64   `json:"memoryBytes"`
		MemoryLimitBytes int64   `json:"memoryLimitBytes"`
		CPULimit         float64 `json:"cpuLimit"`
	} `json:"containers"`
}

func topCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "top",
		Short: "The CPU and memory in use now, by each one that runs",
		Long: `Shows what each running container uses now: CPU in percent of one core (200% is
two cores busy) and memory in use, with the limit of each when it has one. When
the server cannot measure it, the command says why.`,
		Example: `  capibox top
  capibox top -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var rep usageReport
			if err := c.Do(cmd.Context(), "GET", c.ws("/infra/usage"), nil, &rep); err != nil {
				return err
			}
			if output == "table" && !rep.Available {
				return errors.New(rep.Note)
			}
			if output == "table" && len(rep.Containers) == 0 {
				fmt.Printf("Nothing to measure is running in the workspace %s (capibox running lists what runs).\n", c.workspaceName())
				return nil
			}
			return render(output, rep.Containers, func(t *table) {
				t.head("NAME", "CPU", "MEMORY")
				for _, ct := range rep.Containers {
					cpu := fmt.Sprintf("%.1f%%", ct.CPUPercent)
					if ct.CPULimit > 0 {
						cpu += fmt.Sprintf(" / %.0f%%", ct.CPULimit*100)
					}
					t.row(ct.Name, cpu, memory(ct.MemoryBytes, ct.MemoryLimitBytes))
				}
			})
		},
	}
	outputFlag(cmd, &output)
	return cmd
}

// memory shows bytes in use, and the limit when there is one.
func memory(used, limit int64) string {
	s := sizeText(used)
	if limit > 0 {
		s += " / " + sizeText(limit) + fmt.Sprintf(" (%.0f%%)", float64(used)/float64(limit)*100)
	}
	return s
}
