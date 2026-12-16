package daemon

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/clobrano/ghwatch/internal/config"
)

// ErrNotRunning is returned by Stop when no daemon listens on the socket.
var ErrNotRunning = errors.New("no daemon running")

// Stop stops the running daemon, whichever build it is from: it asks the
// socket which process listens on it and sends it SIGTERM, so it needs no
// command the daemon may not know. It waits up to 5s for the daemon to
// go, and returns its pid.
func Stop(paths config.Paths) (int, error) {
	conn, err := net.Dial("unix", paths.Socket())
	if err != nil {
		return 0, ErrNotRunning
	}
	pid, err := peerPID(conn.(*net.UnixConn))
	conn.Close()
	if err != nil {
		return 0, fmt.Errorf("stop: %w; use: pkill -x ghwatch", err)
	}
	if pid <= 0 || pid == syscall.Getpid() {
		return 0, fmt.Errorf("stop: unexpected daemon pid %d", pid)
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return 0, fmt.Errorf("stop daemon (pid %d): %w", pid, err)
	}
	// The daemon removes its socket on the way out.
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		c, err := net.Dial("unix", paths.Socket())
		if err != nil {
			return pid, nil
		}
		c.Close()
	}
	return pid, errors.New("stop: the daemon is still running after 5s")
}

var buildID = sync.OnceValue(func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	f, err := os.Open(exe)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
})

// BuildID identifies the running binary: a hash of the executable's
// contents, the same for every process started from the same build. It
// is empty when the executable cannot be read.
func BuildID() string { return buildID() }
