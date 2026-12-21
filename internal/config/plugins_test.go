package config

import (
	"strings"
	"testing"
)

// The configuration grants a plugin rights by their names, each once.
func TestTheConfigurationGrantsAPluginRights(t *testing.T) {
	for _, test := range []struct {
		rights []string
		wrong  string
	}{
		{[]string{"release", "actions"}, ""},
		{nil, ""},
		{[]string{"everything"}, `rights: "everything" is no right of a plugin`},
		{[]string{"pages", "forms", "pages"}, `"pages" is no right of a plugin, or named twice`},
	} {
		err := Plugin{URL: "http://localhost:9301", Rights: test.rights}.validate()
		if test.wrong == "" && err != nil || test.wrong != "" && (err == nil || !strings.Contains(err.Error(), test.wrong)) {
			t.Errorf("%v: %v", test.rights, err)
		}
	}
}

// The sandbox of a program is required, off or as the system can, with absolute paths to read and to write; a plugin
// at an url has a container of its own instead.
func TestTheSandboxOfAPlugin(t *testing.T) {
	for _, test := range []struct {
		plugin Plugin
		wrong  string
	}{
		{Plugin{Exec: "/camus-weather"}, ""},
		{Plugin{Exec: "/camus-weather", Sandbox: PluginSandbox{Mode: SandboxRequired, Read: []string{"/run/token"},
			Write: []string{"/data/weather"}}}, ""},
		{Plugin{Exec: "/camus-weather", Sandbox: PluginSandbox{Mode: SandboxOff}}, ""},
		{Plugin{Exec: "/camus-weather", Sandbox: PluginSandbox{Mode: "strict"}}, `sandbox.mode: "strict"`},
		{Plugin{Exec: "/camus-weather", Sandbox: PluginSandbox{Mode: SandboxOff, Read: []string{"/run"}}},
			"not with mode off"},
		{Plugin{Exec: "/camus-weather", Sandbox: PluginSandbox{Read: []string{"run/token"}}}, `sandbox.read: "run/token"`},
		{Plugin{Exec: "/camus-weather", Sandbox: PluginSandbox{Write: []string{"/data/../etc"}}}, "sandbox.write"},
		{Plugin{Exec: "/camus-weather", Sandbox: PluginSandbox{Write: []string{"/"}}}, "sandbox.write"},
		{Plugin{URL: "http://localhost:9301", Sandbox: PluginSandbox{Mode: SandboxRequired}}, "a container of its own"},
	} {
		err := test.plugin.validate()
		if test.wrong == "" && err != nil || test.wrong != "" && (err == nil || !strings.Contains(err.Error(), test.wrong)) {
			t.Errorf("%+v: %v", test.plugin.Sandbox, err)
		}
	}
}
