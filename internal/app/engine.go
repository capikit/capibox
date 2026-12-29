package app

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/capikit/capibox/internal/config"
	"github.com/capikit/capibox/internal/container"
	"github.com/capikit/capibox/internal/docker"
)

// containerEngine picks what runs the containers. "auto" prefers the built-in
// engine (no extra software); "docker" uses the daemon at docker_host.
func containerEngine(cfg *config.Config, log *slog.Logger) (container.Engine, error) {
	mode := strings.ToLower(strings.TrimSpace(cfg.ContainerEngine))
	if cfg.Paused {
		log.Warn("this server is paused: containers, schedules, automatic backups and updates and new certificates do not start by themselves")
		return nil, nil
	}
	switch mode {
	case "off", "none", "disabled":
		log.Info("containers are disabled")
		return nil, nil
	case "docker":
		dock, err := docker.New(cfg.DockerHost)
		if err != nil {
			return nil, err
		}
		log.Info("containers run on Docker", "host", cfg.DockerHost)
		return container.Docker{C: dock}, nil
	case "", "auto", "builtin", "built-in":
	default:
		return nil, fmt.Errorf("container_engine must be auto, builtin, docker or off (got %q)", cfg.ContainerEngine)
	}
	memory, err := container.DefaultMemory(cfg.DefaultMemoryMB, container.MachineMemoryMB())
	if err != nil {
		return nil, err
	}
	n, err := container.NewNative(filepath.Join(cfg.DataDir, "containers"), log)
	if err == nil {
		n.SetDefaultMemory(memory)
		log.Info("containers without a memory limit", "may use MB", memory)
		limits := "enforced"
		if note := n.LimitsNote(); note != "" {
			limits = note
		}
		log.Info("built-in container engine ready", "limits", limits)
		return n, nil
	}
	if mode == "builtin" || mode == "built-in" {
		return nil, err
	}
	// Fall back to a Docker daemon the server's user can already reach.
	if dock, derr := docker.New(cfg.DockerHost); derr == nil {
		vctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_, verr := dock.Version(vctx)
		cancel()
		if verr == nil {
			log.Info("built-in container engine unavailable; using Docker", "reason", err, "host", cfg.DockerHost)
			return container.Docker{C: dock}, nil
		}
	}
	log.Warn("containers are unavailable", "reason", err)
	return nil, nil
}

// builtIn is e when it is the built-in engine, else nil.
func builtIn(e container.Engine) *container.Native {
	n, _ := e.(*container.Native)
	return n
}

// containerNote explains limits that are not enforced ("": all are).
func containerNote(e container.Engine) string {
	if n := builtIn(e); n != nil {
		return n.LimitsNote()
	}
	return ""
}
