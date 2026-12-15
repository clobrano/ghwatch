package daemon

import (
	"net"
	"os"
	"runtime"
	"testing"
)

func TestPeerPID(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux only")
	}
	rt, err := os.MkdirTemp("", "gw")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(rt)
	sock := rt + "/s.sock"
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// The listener is this process.
	if pid, err := peerPID(c.(*net.UnixConn)); err != nil || pid != os.Getpid() {
		t.Errorf("peerPID = %d, %v; want %d", pid, err, os.Getpid())
	}
}

func TestBuildID(t *testing.T) {
	id := BuildID()
	if len(id) != 16 || id != BuildID() {
		t.Errorf("BuildID = %q, then %q", id, BuildID())
	}
}
