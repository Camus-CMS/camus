package plugins

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/sandbox"
)

// The program of a plugin is held as far as the system can, without a sandbox where it cannot (or the configuration
// turns it off), and not started at all where the configuration requires one the system cannot give.
func TestHowTheSandboxHoldsAProgram(t *testing.T) {
	dir, given := t.TempDir(), t.TempDir()
	certs := filepath.Join(t.TempDir(), "certs.pem")
	if err := os.WriteFile(certs, []byte("-"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=/usr/bin", "SSL_CERT_FILE=" + certs, "SSL_CERT_DIR=/not/there"}
	full := sandbox.Support{Landlock: 6, Seccomp: true, Network: true}
	for _, test := range []struct {
		name    string
		cfg     config.PluginSandbox
		support sandbox.Support
		held    bool     // started in a sandbox
		lacks   []string // what it does not hold
		reason  string
		wrong   string // the error
	}{
		{"where it can", config.PluginSandbox{}, full, true, []string{}, "", ""},
		{"an older kernel", config.PluginSandbox{}, sandbox.Support{Landlock: 3, Seccomp: true, Network: true}, true,
			[]string{sandbox.HoldPorts}, "", ""},
		{"no network of its own", config.PluginSandbox{}, sandbox.Support{Landlock: 6, Seccomp: true}, true,
			[]string{sandbox.HoldNetwork}, "", ""},
		{"no Landlock", config.PluginSandbox{}, sandbox.Support{Reason: sandbox.ReasonKernel}, false,
			sandbox.Holds, sandbox.ReasonKernel, ""},
		{"turned off", config.PluginSandbox{Mode: config.SandboxOff}, full, false, sandbox.Holds, "", ""},
		{"required", config.PluginSandbox{Mode: config.SandboxRequired}, sandbox.Support{Landlock: 1, Seccomp: true},
			true, []string{sandbox.HoldPorts, sandbox.HoldNetwork}, "", ""},
		{"required, no Landlock", config.PluginSandbox{Mode: config.SandboxRequired},
			sandbox.Support{Reason: sandbox.ReasonPlatform}, false, nil, "", "only Linux has Landlock"},
		{"required, the signals free", config.PluginSandbox{Mode: config.SandboxRequired}, sandbox.Support{Landlock: 5},
			false, nil, "", "it does not hold: processes"},
		{"a path that is not there", config.PluginSandbox{Read: []string{"/not/there"}}, full, false, nil, "",
			"sandbox.read"},
	} {
		t.Run(test.name, func(t *testing.T) {
			spec, state, err := sandboxFor("/camus-weather", dir, env, test.cfg, test.support)
			if test.wrong != "" {
				if err == nil || !strings.Contains(err.Error(), test.wrong) {
					t.Fatalf("%v, want %q", err, test.wrong)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if (spec != nil) != test.held || !slices.Equal(state.Lacks, test.lacks) || state.Reason != test.reason {
				t.Fatalf("spec %+v, state %+v", spec, state)
			}
		})
	}
	spec, state, err := sandboxFor("/camus-weather", dir, env, config.PluginSandbox{Read: []string{given},
		Write: []string{given}, Network: []string{"ollama:11434"}}, full)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Program != "/camus-weather" || !slices.Equal(spec.Read, []string{certs, given}) ||
		!slices.Equal(spec.Write, []string{dir, given}) || spec.Landlock != 6 || !spec.Network {
		t.Errorf("spec: %+v", spec)
	}
	if !slices.Equal(state.Network, []string{"ollama:11434"}) {
		t.Errorf("the hosts of the configuration: %v", state.Network)
	}
	home := withHome([]string{"PATH=/usr/bin", "HOME=/home/camus", "TMPDIR=/tmp"}, dir, nil)
	if !slices.Equal(home, []string{"PATH=/usr/bin", "HOME=" + dir, "TMPDIR=" + dir}) {
		t.Errorf("the environment: %v", home)
	}
	// a HOME the configuration sets stays, for its files (credentials, say) that sandbox.read lets the program read
	home = withHome([]string{"PATH=/usr/bin", "HOME=/srv/weather", "TMPDIR=/tmp"}, dir, map[string]string{
		"HOME": "/srv/weather",
	})
	if !slices.Equal(home, []string{"PATH=/usr/bin", "HOME=/srv/weather", "TMPDIR=" + dir}) {
		t.Errorf("the environment with a HOME of its own: %v", home)
	}
}
