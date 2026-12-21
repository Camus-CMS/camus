package sandbox

import (
	"slices"
	"testing"
)

// What a sandbox holds follows from the version of Landlock, the filter of system calls, and whether the system lets
// a program have a network of its own.
func TestWhatASandboxHolds(t *testing.T) {
	for _, test := range []struct {
		support      Support
		holds, lacks []string
	}{
		{Support{Reason: ReasonPlatform}, nil, Holds},
		{Support{Seccomp: true, Network: true, Reason: ReasonKernel}, nil, Holds},
		{Support{Landlock: 1}, []string{HoldFiles}, []string{HoldProcesses, HoldPorts, HoldNetwork}},
		{Support{Landlock: 1, Network: true}, []string{HoldFiles, HoldNetwork}, []string{HoldProcesses, HoldPorts}},
		{Support{Landlock: 3, Seccomp: true}, []string{HoldFiles, HoldProcesses}, []string{HoldPorts, HoldNetwork}},
		{Support{Landlock: 4}, []string{HoldFiles}, []string{HoldProcesses, HoldPorts, HoldNetwork}},
		{Support{Landlock: 4, Seccomp: true}, []string{HoldFiles, HoldProcesses, HoldPorts}, []string{HoldNetwork}},
		{Support{Landlock: 6}, []string{HoldFiles, HoldProcesses}, []string{HoldPorts, HoldNetwork}},
		{Support{Landlock: 7, Seccomp: true}, []string{HoldFiles, HoldProcesses, HoldPorts}, []string{HoldNetwork}},
		{Support{Landlock: 7, Seccomp: true, Network: true}, Holds, nil},
	} {
		holds, lacks := test.support.Holds()
		if !slices.Equal(holds, test.holds) || !slices.Equal(lacks, test.lacks) {
			t.Errorf("%+v: holds %v, lacks %v", test.support, holds, lacks)
		}
	}
}
