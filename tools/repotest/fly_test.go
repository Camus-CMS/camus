package repotest

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// fakeFly is a fly that writes each call into log, one line each, and the first two lines of the configuration it
// deploys; it knows the app where exists holds "app", and the machine camus-wake where it holds "waker".
const fakeFly = `#!/usr/bin/env bash
echo "$*" >> "$FLY_LOG"
case "$1" in
status) [[ $FLY_EXISTS == *app* ]] ;;
machine) if [[ $2 == list && $FLY_EXISTS == *waker* ]]; then echo "148e123 camus-wake stopped fra"; fi ;;
deploy) while [[ $# -gt 0 ]]; do if [[ $1 == --config ]]; then head -2 "$2" >> "$FLY_LOG"; fi; shift; done ;;
esac
`

// runFly runs deploy/fly/fly.sh deploy for the app my-camus in fra with the fake fly and returns the calls and what
// the script printed.
func runFly(t *testing.T, exists string) (calls []string, out string) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "fly"), []byte(fakeFly), 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "fly.log")
	script, err := filepath.Abs("deploy/fly/fly.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", script, "deploy", "my-camus", "fra")
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "FLY_LOG="+log,
		"FLY_EXISTS="+exists)
	printed, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fly.sh deploy: %v\n%s", err, printed)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n"), string(printed)
}

// fly.toml stops the machine while nobody visits and starts it at a request; fly.sh sets up a new app with its
// secrets, the machine and the one that wakes it with the same token, and later deploys only, unless the waker is gone.
func TestTheScriptOfFly(t *testing.T) {
	config, err := os.ReadFile("deploy/fly/fly.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		`auto_stop_machines = "stop"`, "auto_start_machines = true", "min_machines_running = 0",
		`destination = "/data"`, "internal_port = 8080",
	} {
		if !strings.Contains(string(config), "\n  "+line+"\n") {
			t.Errorf("fly.toml has no %q", line)
		}
	}

	calls, out := runFly(t, "")
	all := strings.Join(calls, "\n")
	made := regexp.MustCompile(`(?m)CAMUS_ADMIN_PASSWORD=([0-9a-f]{32}) CAMUS_WAKE_TOKEN=([0-9a-f]{64})$`).
		FindStringSubmatch(all)
	if made == nil {
		t.Fatalf("no password and token as secrets in\n%s", all)
	}
	for _, parts := range [][]string{
		{"apps create my-camus --org personal"},
		{"secrets set --stage --app my-camus CAMUS_ADMIN_USER=admin CAMUS_ADMIN_PASSWORD=" + made[1]},
		{"deploy ", "--app my-camus --ha=false"},
		{`app = "my-camus"`}, {`primary_region = "fra"`},
		{"machine run ghcr.io/camus-cms/camus:latest wake https://my-camus.fly.dev", "--name camus-wake",
			"--region fra", "--schedule hourly", "--restart no", "--env CAMUS_WAKE_TOKEN=" + made[2]},
	} {
		if !called(calls, parts...) {
			t.Errorf("a new app: no call with %q in\n%s", parts, all)
		}
	}
	if !strings.Contains(out, made[1]) || !strings.Contains(out, "https://my-camus.fly.dev/_camus/") {
		t.Errorf("the script does not name the password and the address:\n%s", out)
	}
	deployed := regexp.MustCompile(`--config (\S+)/fly.toml`).FindStringSubmatch(all)
	if deployed == nil {
		t.Fatalf("no configuration deployed:\n%s", all)
	}
	if _, err := os.Stat(deployed[1]); !os.IsNotExist(err) {
		t.Errorf("the copy of fly.toml stays behind in %s", deployed[1])
	}

	// again: fly.toml anew, the secrets and the waker as they are
	calls, _ = runFly(t, "app waker")
	if !called(calls, "deploy ", "--app my-camus") || called(calls, "apps create") || called(calls, "secrets set") ||
		called(calls, "machine run") {
		t.Errorf("an app that is there:\n%s", strings.Join(calls, "\n"))
	}
	// the waker gone: it comes back with a new token, which the server gets as well
	calls, _ = runFly(t, "app")
	token := regexp.MustCompile(`secrets set --stage --app my-camus CAMUS_WAKE_TOKEN=([0-9a-f]{64})`).
		FindStringSubmatch(strings.Join(calls, "\n"))
	if token == nil || !called(calls, "machine run", "--env CAMUS_WAKE_TOKEN="+token[1]) || called(calls, "apps create") {
		t.Errorf("an app without the waker:\n%s", strings.Join(calls, "\n"))
	}
}
