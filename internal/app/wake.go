package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/server"
	"github.com/camus-cms/camus/internal/transport"
)

const wakeUsage = `Waking an editorial server

  camus wake [-token-env <name>] [-token-file <file>] [-timeout <duration>] <address>

Sends the wake to the editorial server at <address> (https://www.example.org, the path /_camus/wake added) and prints
its answer: when the next work is due. The token is that of editorial.wake on the server, read from the variable
-token-env (CAMUS_WAKE_TOKEN) or the file -token-file. A timer of a platform runs it in the image itself, which has no
curl: a job of Azure Container Apps, a machine of Fly.io with a schedule, a CronJob of Kubernetes. The exit code is 1
when the server cannot be reached or does not answer 200, so that the platform tries again.
`

// wakeTimeout is how long camus wake waits by default: a platform starts the server first (a minute where it lists a
// bucket), a request for an editorial server that stands by waits up to 90 seconds for the lease, and the wake itself
// lasts up to 2 minutes.
const wakeTimeout = 5 * time.Minute

// runWake runs "camus wake …" and returns the exit code (0 woken, 1 error, 2 wrong usage).
func runWake(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("wake", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, wakeUsage) }
	tokenEnv := flags.String("token-env", "CAMUS_WAKE_TOKEN", "the variable that holds the token")
	tokenFile := flags.String("token-file", "", "the file that holds the token, instead of the variable")
	timeout := flags.Duration("timeout", wakeTimeout, "how long to wait for the answer")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 1 {
		flags.Usage()
		return 2
	}
	token, err := wakeToken(*tokenEnv, *tokenFile)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	address, err := wakeAddress(flags.Arg(0))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	if err := wake(ctx, transport.HTTPClient(0), address, token, stdout); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

// wakeToken reads the token from the file, or else from the variable of the environment; empty is an error, as the
// server would refuse the wake.
func wakeToken(variable, file string) (string, error) {
	if file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("the token of the wake: %w", err)
		}
		if token := strings.TrimSpace(string(data)); token != "" {
			return token, nil
		}
		return "", fmt.Errorf("the token of the wake: %s is empty", file)
	}
	if token := strings.TrimSpace(os.Getenv(variable)); token != "" {
		return token, nil
	}
	return "", fmt.Errorf("the token of the wake: %s is not set (or name another with -token-env or -token-file)",
		variable)
}

// wakeAddress is the address of the wake on the server at address: its path WakePath, unless it already ends so.
// Only https, or http to the machine itself, carries the token.
func wakeAddress(address string) (string, error) {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("%q is no address of a server (https://www.example.org)", address)
	}
	local := parsed.Hostname() == "localhost" || parsed.Hostname() == "127.0.0.1" || parsed.Hostname() == "::1"
	if parsed.Scheme != "https" && (parsed.Scheme != "http" || !local) {
		return "", fmt.Errorf("%q: the token goes over https only (http to localhost)", address)
	}
	if !strings.HasSuffix(parsed.Path, server.WakePath) {
		parsed.Path = strings.TrimSuffix(parsed.Path, "/") + server.WakePath
	}
	return parsed.String(), nil
}

// wake posts the wake with the token and copies the answer of the server to out; an answer other than 200 is an
// error that holds the beginning of its text.
func wake(ctx context.Context, client *http.Client, address, token string, out io.Writer) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, http.NoBody)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("the wake: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		text, _ := io.ReadAll(io.LimitReader(response.Body, 512))
		return fmt.Errorf("the wake: %s answered %s: %s", address, response.Status, strings.TrimSpace(string(text)))
	}
	if _, err := io.Copy(out, response.Body); err != nil {
		return fmt.Errorf("the wake: %w", err)
	}
	return nil
}
