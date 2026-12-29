package ctl

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/capikit/capibox/internal/infra/resource"
)

// interrupted is the exit code of a command ended with Ctrl+C, as shells
// count it.
const interrupted = 130

func runCmd() *cobra.Command {
	var output, name string
	var withInput bool
	cmd := &cobra.Command{
		Use:   "run IMAGE [flags] [-- COMMAND ARGS...]",
		Short: "Run a container once, to its end, and remove it: its output and its exit code come here",
		Long: `Runs a container once, to its end, and removes it: a task, a test, a look inside
an image. What the program writes comes here as it goes, and capibox ends with
its exit code. Ctrl+C ends the container too.

What follows -- runs in the place of the image's own command. With --stdin the
program reads what is piped in here.

One that is kept running is capibox container create; one that runs many times,
or on a schedule, is capibox job create.`,
		Example: `  capibox run alpine:3 -- echo hello
  capibox run postgres:17 --env PGPASSWORD=secret:db/password -- pg_dump -h db -U postgres shop > shop.sql
  capibox run postgres:17 -i --env PGPASSWORD=secret:db/password -- psql -h db -U postgres < changes.sql
  capibox run python:3.13 --volumes reports:/reports --timeout-sec 600 -- python /reports/monthly.py
  capibox run alpine:3 -o json -- date`,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) == 0 {
				return errors.New("name the image to run: capibox run alpine:3 -- date")
			}
			return nil
		},
	}
	read := specFlags(cmd, runFields())
	cmd.Flags().StringVar(&name, "name", "", "what it is called while it runs (default: run)")
	cmd.Flags().BoolVarP(&withInput, "stdin", "i", false, fmt.Sprintf("send the program what is piped in here (up to %d MB)", maxInput>>20))
	cmd.Flags().StringVarP(&output, "output", "o", "", "everything at the end, as json or yaml: exitCode, stdout, stderr, durationMs")
	// The commands that go into a container call it --workdir.
	cmd.Flags().SetNormalizeFunc(func(_ *pflag.FlagSet, name string) pflag.NormalizedName {
		if name == "workdir" {
			name = "work-dir"
		}
		return pflag.NormalizedName(name)
	})
	cmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		if words := cmd.Flags().Args(); len(words) > 1 { // capibox run alpine:3 ls -la
			return fmt.Errorf("%w: the command to run goes after --, as in capibox run %s -- %s ...", err, words[0], strings.Join(words[1:], " "))
		}
		return err
	})
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if output != "" && output != "json" && output != "yaml" {
			return fmt.Errorf("unknown output %q: use json or yaml", output)
		}
		body, err := read()
		if err != nil {
			return err
		}
		body["image"] = args[0]
		if len(args) > 1 {
			body["command"] = args[1:]
		}
		if name != "" {
			body["name"] = name
		}
		c, err := connect()
		if err != nil {
			return err
		}
		if withInput {
			if err := sendInput(body); err != nil {
				return err
			}
		}
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
		defer stop()
		run := c.runOnce
		if output != "" {
			run = func(ctx context.Context, body map[string]any) (int, error) { return c.runWhole(ctx, body, output) }
		}
		code, err := run(ctx, body)
		if err != nil && ctx.Err() != nil {
			fmt.Fprintln(stderr, "Interrupted: the server ends the container and removes it.")
			return exitWith(interrupted, nil)
		}
		return exitWith(code, err)
	}
	return cmd
}

// runFields are the fields of a container that runs once, as flags. The image
// and the command are the words of the line.
func runFields() []resource.Field {
	return slices.DeleteFunc(resource.RunFields(), func(f resource.Field) bool {
		return f.Name == "image" || f.Name == "command"
	})
}

// sendInput gives the program standard input to read: as text, or in base64
// when it is something else.
func sendInput(body map[string]any) error {
	if _, typed := terminal(); typed {
		fmt.Fprintln(stderr, "Type what the program reads, then Ctrl+D on a line of its own.")
	}
	b, err := readStdin()
	if err != nil {
		return err
	}
	if utf8.Valid(b) {
		body["stdin"] = string(b)
		return nil
	}
	body["stdin"], body["stdinEncoding"] = base64.StdEncoding.EncodeToString(b), "base64"
	return nil
}

// written is what a program wrote, as the server sent it.
func written(text, encoding string) (string, error) {
	if encoding != "base64" {
		return text, nil
	}
	b, err := base64.StdEncoding.DecodeString(text)
	return string(b), err
}

// askToRun sends the request that runs a container. The answer lasts as long
// as the container does; closing it ends the container.
func (c *Client) askToRun(ctx context.Context, path string, body map[string]any) (*http.Response, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // an input full of < and & would grow past what a request may have
	if err := enc.Encode(body); err != nil {
		return nil, err
	}
	return c.Stream(ctx, "POST", c.ws(path), &b, "application/json")
}

// runOnce runs a container and passes on what it writes as it comes. It
// answers the program's exit code.
func (c *Client) runOnce(ctx context.Context, body map[string]any) (int, error) {
	resp, err := c.askToRun(ctx, "/run", body)
	if err != nil {
		return -1, err
	}
	defer resp.Body.Close()
	lines := json.NewDecoder(resp.Body)
	for {
		var l struct {
			Message  string `json:"message"` // of the server: it pulls the image
			Stream   string `json:"stream"`
			Text     string `json:"text"`
			Encoding string `json:"encoding"`
			ExitCode *int   `json:"exitCode"`
			Error    string `json:"error"`
		}
		if err := lines.Decode(&l); err != nil {
			return -1, fmt.Errorf("the server stopped answering before the container ended: %w", err)
		}
		text, err := written(l.Text, l.Encoding)
		if err != nil {
			return -1, fmt.Errorf("unexpected answer from the server: %w", err)
		}
		switch {
		case l.ExitCode != nil:
			return ended(*l.ExitCode, l.Error)
		case l.Error != "":
			return ended(-1, l.Error)
		case l.Stream == "stderr":
			_, err = io.WriteString(stderr, text)
		case l.Stream != "":
			_, err = io.WriteString(os.Stdout, text)
		case l.Message != "":
			fmt.Fprintln(stderr, l.Message)
		}
		if err != nil {
			return -1, fmt.Errorf("write what the program said: %w", err)
		}
	}
}

// runWhole runs a container and prints everything about it when it ends.
func (c *Client) runWhole(ctx context.Context, body map[string]any, output string) (int, error) {
	resp, err := c.askToRun(ctx, "/run?wait=1", body)
	if err != nil {
		return -1, err
	}
	defer resp.Body.Close()
	var all struct {
		ExitCode   int    `json:"exitCode"`
		Stdout     string `json:"stdout"`
		StdoutEnc  string `json:"stdoutEncoding,omitempty"`
		Stderr     string `json:"stderr"`
		StderrEnc  string `json:"stderrEncoding,omitempty"`
		DurationMs int64  `json:"durationMs"`
		Truncated  bool   `json:"truncated"`
		Error      string `json:"error,omitempty"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&all); err != nil {
		return -1, fmt.Errorf("unexpected answer from the server: %w", err)
	}
	if err := render(output, all, nil); err != nil {
		return -1, err
	}
	return ended(all.ExitCode, all.Error)
}

// ended is how the command ends after the container did: with the program's
// exit code, or with an error when the program did not get to its end. What
// made it fail, when the server knows (a volume that is full), is told beside
// its code.
func ended(code int, why string) (int, error) {
	switch {
	case why == "":
		return code, nil
	case code > 0:
		fmt.Fprintln(stderr, why)
		return code, nil
	}
	return -1, errors.New(why)
}
