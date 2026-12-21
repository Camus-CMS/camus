//go:build !linux

package sandbox

import (
	"net"
	"time"
)

// Probe says what the system lets a sandbox hold: elsewhere than on Linux, nothing.
func Probe() Support { return Support{Reason: ReasonPlatform} }

// Command cannot hold a program elsewhere than on Linux.
func Command(Spec, []string) (*Cmd, error) { return nil, ErrUnsupported }

// Listener: elsewhere than on Linux no program has a network of its own.
func (c *Cmd) Listener(time.Duration) (net.Listener, error) { return nil, ErrUnsupported }
