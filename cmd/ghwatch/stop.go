package main

import (
	"errors"
	"fmt"
	"io"

	"github.com/clobrano/ghwatch/internal/config"
	"github.com/clobrano/ghwatch/internal/daemon"
)

// cmdStop stops the running daemon, whichever build it is from.
func cmdStop(paths config.Paths, out io.Writer) error {
	pid, err := daemon.Stop(paths)
	if errors.Is(err, daemon.ErrNotRunning) {
		fmt.Fprintln(out, "no daemon running")
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "stopped the daemon (pid %d)\n", pid)
	return nil
}
