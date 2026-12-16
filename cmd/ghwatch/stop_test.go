package main

import (
	"bytes"
	"os"
	"testing"

	"github.com/clobrano/ghwatch/internal/config"
)

func TestStopWithoutDaemon(t *testing.T) {
	rt, err := os.MkdirTemp("", "gw")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(rt)
	var out bytes.Buffer
	if err := cmdStop(config.Paths{RuntimeDir: rt}, &out); err != nil || out.String() != "no daemon running\n" {
		t.Errorf("stop = %q, %v", out.String(), err)
	}
}
