// Command budgets measures what Camus may not get worse at, and compares it with the budgets in budgets.yaml: the size
// of the program, how long a live and an editorial server take to start, and how long a live server takes to answer a
// page and a search. The job "Budgets" of the CI runs it on every push and pull request (see "Budgets" in
// CONTRIBUTING.md).
//
// A budget only falls. With -tighten the command lowers one that a measurement is well under, keeping room for the
// noise of the machine; raising one takes a line "Budget-Raised: <name>: <why>" in a commit that does it, which
// -raised-since checks. Times depend on the machine: they are checked on the runner of the CI (linux/amd64, with CI
// set) and shown elsewhere; the size is checked everywhere, for the program is built for linux/amd64 wherever this
// runs, as the image builds it.
//
//	go run ./tools/budgets                      measure and compare
//	go run ./tools/budgets -tighten             and lower the budgets the measurements allow
//	go run ./tools/budgets -raised-since <rev>  check that each budget raised since rev has its reason
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// budgetsFile is the file of the budgets, relative to the root of the repository.
const budgetsFile = "tools/budgets/budgets.yaml"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "budgets:", err)
		os.Exit(1)
	}
}

func run() error {
	tighten := flag.Bool("tighten", false, "lower the budgets in "+budgetsFile+" that the measurements allow")
	raisedSince := flag.String("raised-since", "", "only check that each budget raised since this revision says why")
	strict := flag.Bool("times", false, "check the times on this machine too, not only on the runner of the CI")
	flag.Parse()
	root, err := gitOutput("", "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	root = strings.TrimSpace(root)
	path := filepath.Join(root, budgetsFile)
	text, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	budgets, err := parse(string(text))
	if err != nil {
		return fmt.Errorf("%s: %w", budgetsFile, err)
	}
	if *raisedSince != "" {
		return checkRaised(root, *raisedSince, budgets)
	}
	work, err := os.MkdirTemp("", "camus-budgets-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(work) }()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	measured, err := measure(ctx, root, work)
	if err != nil {
		return err
	}
	checkTimes := *strict || (os.Getenv("CI") != "" && runtime.GOOS == "linux" && runtime.GOARCH == "amd64")
	results := compare(budgets, measured, checkTimes)
	lowered := tightened(budgets, measured, checkTimes)
	fmt.Print(table(results, false) + proposals(lowered, false))
	if summary := os.Getenv("GITHUB_STEP_SUMMARY"); summary != "" {
		if err := appendTo(summary, "## Budgets\n\n"+table(results, true)+proposals(lowered, true)); err != nil {
			return err
		}
	}
	if *tighten {
		if len(lowered) > 0 {
			//nolint:gosec // G703: the file of the budgets in the repository, or the one -budgets names
			if err := os.WriteFile(path, []byte(rewrite(string(text), lowered)), 0o600); err != nil {
				return err
			}
			fmt.Printf("\nLowered in %s: %s\n", budgetsFile, strings.Join(sortedNames(lowered), ", "))
		}
	}
	var over []string
	for _, result := range results {
		if result.Over {
			over = append(over, result.Name)
		}
	}
	if len(over) > 0 {
		return fmt.Errorf("over budget: %s (make it faster or smaller, or raise the budget with a line "+
			"\"Budget-Raised: <name>: <why>\" in the commit, see CONTRIBUTING.md)", strings.Join(over, ", "))
	}
	return nil
}

// ---- The file of the budgets -------------------------------------------------------------------------------------

// budgetLine is a line of a budget: its name, its limit and what follows (a comment).
var budgetLine = regexp.MustCompile(`^([a-z][a-z0-9_.]*):[ \t]*([0-9]+(?:\.[0-9]+)?)(.*)$`)

// parse reads the budgets: a line "name: number" each, with a comment after it where it has one. The name ends with
// its unit: _bytes, _ms.
func parse(text string) (map[string]float64, error) {
	budgets := map[string]float64{}
	for number, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		match := budgetLine.FindStringSubmatch(line)
		if match == nil {
			return nil, fmt.Errorf("line %d is no budget (name: number): %q", number+1, line)
		}
		if unit(match[1]) == "" {
			return nil, fmt.Errorf("line %d: the name %s ends with no unit (_bytes, _ms)", number+1, match[1])
		}
		limit, err := strconv.ParseFloat(match[2], 64)
		if err != nil {
			return nil, err
		}
		budgets[match[1]] = limit
	}
	return budgets, nil
}

// rewrite is the text of the budgets with the limits of lowered in place of theirs, the comments kept.
func rewrite(text string, lowered map[string]float64) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		match := budgetLine.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		if limit, ok := lowered[match[1]]; ok {
			value := format(match[1], limit)
			// the comment stays in its column, as far as the shorter or longer number lets it
			rest := match[3]
			if pad := len(match[2]) - len(value); pad > 0 && strings.HasPrefix(rest, " ") {
				rest = strings.Repeat(" ", pad) + rest
			} else if pad < 0 {
				rest = " " + strings.TrimLeft(rest, " ")
				if strings.TrimSpace(rest) == "" {
					rest = ""
				}
			}
			lines[i] = match[1] + ": " + value + rest
		}
	}
	return strings.Join(lines, "\n")
}

// unit is the unit of a budget, by the end of its name.
func unit(name string) string {
	switch {
	case strings.HasSuffix(name, "_bytes"):
		return "bytes"
	case strings.HasSuffix(name, "_ms"):
		return "ms"
	}
	return ""
}

// isTime says whether a budget is of a time, which depends on the machine.
func isTime(name string) bool { return unit(name) == "ms" }

// format writes a value of a budget as the file has it: bytes whole, milliseconds to three digits (a page of a
// release answers in a tenth of one).
func format(name string, value float64) string {
	decimals := 0
	switch {
	case unit(name) == "bytes" || value >= 100:
	case value >= 10:
		decimals = 1
	default:
		decimals = 2
	}
	return strconv.FormatFloat(value, 'f', decimals, 64)
}

// ---- Comparing ---------------------------------------------------------------------------------------------------

// result is a budget and what was measured of it.
type result struct {
	Name     string
	Limit    float64
	Measured float64
	Checked  bool // false: a time measured on another machine than the runner of the CI, or nothing measured
	Over     bool
}

// compare puts the measurements beside the budgets, the times checked only where checkTimes says so.
func compare(budgets, measured map[string]float64, checkTimes bool) []result {
	var results []result
	for _, name := range sortedNames(budgets) {
		value, ok := measured[name]
		checked := ok && (checkTimes || !isTime(name))
		results = append(results, result{
			Name: name, Limit: budgets[name], Measured: value, Checked: checked,
			Over: checked && value > budgets[name],
		})
	}
	return results
}

// The room a tightened budget keeps above what was measured, for the noise of the machine: a share of it, and at least
// some milliseconds, for a time of a tenth of a millisecond doubles with a hiccup of the runner. A size varies with the
// version of Go alone, a start with the disk and the scheduler of the runner, an answer least of the times.
const (
	sizeRoom     = 1.02
	startRoom    = 1.5
	startRoomMs  = 100
	answerRoom   = 1.3
	answerRoomMs = 0.5
	lowerBy      = 0.05 // a budget is lowered only where it falls by more than this share, not for every small noise
)

// withRoom is a measurement with the room a tightened budget keeps above it.
func withRoom(name string, value float64) float64 {
	switch {
	case !isTime(name):
		return value * sizeRoom
	case strings.HasPrefix(name, "start."):
		return max(value*startRoom, value+startRoomMs)
	}
	return max(value*answerRoom, value+answerRoomMs)
}

// tightened are the budgets the measurements allow to lower: each to what was measured and its room, where that is
// lower by more than lowerBy. A time is lowered only where it is checked, on the runner of the CI.
func tightened(budgets, measured map[string]float64, checkTimes bool) map[string]float64 {
	lowered := map[string]float64{}
	for name, limit := range budgets {
		value, ok := measured[name]
		if !ok || (isTime(name) && !checkTimes) {
			continue
		}
		proposed, err := strconv.ParseFloat(format(name, withRoom(name, value)), 64)
		if err == nil && proposed < limit*(1-lowerBy) {
			lowered[name] = proposed
		}
	}
	return lowered
}

// table shows the results as text, or as a table of Markdown for the summary of the job.
func table(results []result, markdown bool) string {
	var out strings.Builder
	if markdown {
		out.WriteString("| Budget | Measured | Limit | |\n|---|---:|---:|---|\n")
	}
	for _, res := range results {
		state := "ok"
		switch {
		case res.Measured == 0:
			state = "not measured"
		case res.Over:
			state = "OVER"
		case !res.Checked:
			state = "shown (times are checked on the runner of the CI)"
		}
		measured := format(res.Name, res.Measured) + " " + unit(res.Name)
		limit := format(res.Name, res.Limit) + " " + unit(res.Name)
		if markdown {
			fmt.Fprintf(&out, "| `%s` | %s | %s | %s |\n", res.Name, measured, limit, state)
		} else {
			fmt.Fprintf(&out, "%-22s %18s  of %18s  %s\n", res.Name, measured, limit, state)
		}
	}
	return out.String()
}

// proposals say which budgets the measurements allow to lower, and to what: the lines to put into budgets.yaml, as
// -tighten does on the machine it runs on.
func proposals(lowered map[string]float64, markdown bool) string {
	if len(lowered) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString("\nThe measurements allow to lower (go run ./tools/budgets -tighten):\n")
	if markdown {
		out.WriteString("\n```yaml\n")
	}
	for _, name := range sortedNames(lowered) {
		fmt.Fprintf(&out, "%s: %s\n", name, format(name, lowered[name]))
	}
	if markdown {
		out.WriteString("```\n")
	}
	return out.String()
}

// ---- Raising a budget --------------------------------------------------------------------------------------------

// raisedLine names a budget a commit raises, and why: "Budget-Raised: size.camus_bytes: the AVIF encoder".
var raisedLine = regexp.MustCompile(`(?m)^Budget-Raised:[ \t]*([a-z][a-z0-9_.]*):[ \t]*\S`)

// checkRaised checks that every budget higher now than at the revision since has its reason in a commit after it.
func checkRaised(root, since string, budgets map[string]float64) error {
	before, err := gitOutput(root, "show", since+":"+budgetsFile)
	if err != nil {
		// a revision without the file: nothing to compare with
		fmt.Printf("%s has no %s: nothing to compare\n", since, budgetsFile)
		return nil //nolint:nilerr // the file is new
	}
	old, err := parse(before)
	if err != nil {
		return fmt.Errorf("%s at %s: %w", budgetsFile, since, err)
	}
	messages, err := gitOutput(root, "log", "--format=%B", since+"..HEAD")
	if err != nil {
		return err
	}
	unexplained := unexplainedRaises(old, budgets, messages)
	if len(unexplained) > 0 {
		return fmt.Errorf("raised without a reason: %s (add \"Budget-Raised: <name>: <why>\" to the message of "+
			"the commit that raises it)", strings.Join(unexplained, ", "))
	}
	fmt.Println("No budget raised without a reason since", since)
	return nil
}

// unexplainedRaises are the budgets higher in now than in before that no line "Budget-Raised" of messages names.
func unexplainedRaises(before, now map[string]float64, messages string) []string {
	explained := map[string]bool{}
	for _, match := range raisedLine.FindAllStringSubmatch(messages, -1) {
		explained[match[1]] = true
	}
	var unexplained []string
	for _, name := range sortedNames(now) {
		if old, ok := before[name]; ok && now[name] > old && !explained[name] {
			unexplained = append(unexplained, name)
		}
	}
	return unexplained
}

// ---- Measuring ---------------------------------------------------------------------------------------------------

// The pages a live server answers for the budgets, on the demo site: its start page, an article, a page of the tour,
// and its search, each the median of answers after some to warm up.
var answers = map[string]string{
	"answer.page_ms":    "/",
	"answer.article_ms": "/news/hello-camus",
	"answer.tour_ms":    "/tour/editing",
	"answer.search_ms":  "/search?q=page",
}

const (
	demoHost = "demo.localtest.me"
	starts   = 5   // starts of each server, of which the median counts
	warmUp   = 10  // answers before the measured ones
	asked    = 100 // answers measured, of which the median counts
)

// measure builds Camus, publishes the demo content as the repository has it staged, and measures what the budgets
// name.
func measure(ctx context.Context, root, work string) (map[string]float64, error) {
	measured := map[string]float64{}
	fmt.Println("Building camus for linux/amd64 as the image does …")
	linux := filepath.Join(work, "camus-linux-amd64")
	if err := build(ctx, root, linux, "linux", "amd64"); err != nil {
		return nil, err
	}
	info, err := os.Stat(linux)
	if err != nil {
		return nil, err
	}
	measured["size.camus_bytes"] = float64(info.Size())

	program := linux
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		program = filepath.Join(work, "camus")
		if err := build(ctx, root, program, runtime.GOOS, runtime.GOARCH); err != nil {
			return nil, err
		}
	}
	if err := stage(ctx, root, work); err != nil {
		return nil, err
	}
	editorial := filepath.Join(work, "editorial.yaml")
	live := filepath.Join(work, "live.yaml")
	if err := writeConfigs(work, editorial, live); err != nil {
		return nil, err
	}

	fmt.Println("Starting the editorial server and publishing the demo content …")
	server, err := start(ctx, program, editorial, "/_camus/readyz", "")
	if err != nil {
		return nil, err
	}
	err = publish(ctx, server.base)
	server.stop()
	if err != nil {
		return nil, err
	}
	took, err := medianStart(ctx, program, editorial, "/_camus/readyz", "")
	if err != nil {
		return nil, err
	}
	measured["start.editorial_ms"] = took

	fmt.Println("Starting the live server …")
	took, err = medianStart(ctx, program, live, "/-/readyz", demoHost)
	if err != nil {
		return nil, err
	}
	measured["start.live_ms"] = took
	server, err = start(ctx, program, live, "/-/readyz", demoHost)
	if err != nil {
		return nil, err
	}
	defer server.stop()
	for name, target := range answers {
		took, err := medianAnswer(ctx, server.base+target)
		if err != nil {
			return nil, fmt.Errorf("%s (%s): %w\n%s", name, target, err, server.log())
		}
		measured[name] = took
	}
	return measured, nil
}

// build builds camus for goos and goarch into out, with the flags of the image (see the Dockerfile).
func build(ctx context.Context, root, out, goos, goarch string) error {
	cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-tags", "nodynamic", "-ldflags=-s -w",
		"-o", out, "./cmd/camus")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+goarch)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go build: %w\n%s", err, output)
	}
	return nil
}

// stage puts the content, the themes and the extensions as the Git index has them into work, as the UI tests take
// them, and leaves the plugins out of the definitions of the sites: they are not there.
func stage(ctx context.Context, root, work string) error {
	files, err := gitOutput(root, "ls-files", "-z", "--", "content", "themes", "extensions")
	if err != nil {
		return err
	}
	//nolint:gosec // G204: git with a folder of the measurements, made by the tool itself
	cmd := exec.CommandContext(ctx, "git", "checkout-index", "--force", "-z", "--stdin", "--prefix="+work+"/")
	cmd.Dir = root
	cmd.Stdin = strings.NewReader(files)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git checkout-index: %w\n%s", err, output)
	}
	store := filepath.Join(work, "content", "site-store")
	definitions, err := os.ReadDir(store)
	if err != nil {
		return err
	}
	pluginsBlock := regexp.MustCompile(`(?m)^plugins:\n(?:[ \t]+.*\n?)*`)
	for _, entry := range definitions {
		file := filepath.Join(store, entry.Name())
		text, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		//nolint:gosec // G703: a file staged into the folder of the measurements
		if err := os.WriteFile(file, pluginsBlock.ReplaceAll(text, nil), 0o600); err != nil {
			return err
		}
	}
	return os.MkdirAll(filepath.Join(work, "content", "drafts"), 0o750)
}

// writeConfigs writes the configurations of an editorial and a live server on what stage put into work, the ports
// left to start.
func writeConfigs(work, editorial, live string) error {
	folder := func(name string) string { return filepath.Join(work, name) }
	// a publish answers once its release is ready, which on a busy runner may take longer than the 5s it waits by
	// default; the measurements need it live
	common := fmt.Sprintf("listen: \"127.0.0.1:{port}\"\npublish: {dir: %s, variants: false, wait: 10m}\n",
		folder("releases"))
	editorialConfig := "mode: editorial\n" + common + fmt.Sprintf(`mounts:
  - {path: /sites, driver: fs, dir: %s}
  - {path: /site-store, driver: fs, dir: %s}
  - {path: /library, driver: fs, dir: %s}
  - {path: /themes, driver: fs, dir: %s}
  - {path: /extensions, driver: fs, dir: %s}
  - {path: /languages, driver: fs, dir: %s}
drafts: {dir: %s}
user_settings: {dir: %s}
journal: {dir: %s}
tasks: {dir: %s}
workspaces: {dir: %s}
preview_links: {dir: %s}
trash: {dir: %s}
authz: {dev_user: budgets, dev_roles: [editor, publisher, admin]}
`, folder("content/sites"), folder("content/site-store"), folder("content/library"), folder("themes"),
		folder("extensions"), folder("languages"), folder("content/drafts"), folder("user-settings"),
		folder("journal"), folder("tasks"), folder("workspaces"), folder("preview-links"), folder("trash"))
	if err := os.WriteFile(editorial, []byte(editorialConfig), 0o600); err != nil {
		return err
	}
	return os.WriteFile(live, []byte("mode: live\n"+common), 0o600)
}

// server is a server started for the measurements.
type server struct {
	base   string
	stop   func()
	output *bytes.Buffer
}

// log is what the server wrote, for an error.
func (s server) log() string { return s.output.String() }

// start starts program with the configuration at config on a free port and waits until ready answers 200 (asked for
// host, where one is given).
func start(ctx context.Context, program, config, ready, host string) (server, error) {
	srv, _, err := startTimed(ctx, program, config, ready, host)
	return srv, err
}

// startTimed is start, and how long the server took until it was ready.
func startTimed(ctx context.Context, program, config, ready, host string) (server, time.Duration, error) {
	port, err := freePort()
	if err != nil {
		return server{}, 0, err
	}
	text, err := os.ReadFile(config)
	if err != nil {
		return server{}, 0, err
	}
	withPort := filepath.Join(filepath.Dir(config), "port-"+filepath.Base(config))
	//nolint:gosec // G703: a configuration written into the folder of the measurements
	err = os.WriteFile(withPort, bytes.ReplaceAll(text, []byte("{port}"), []byte(strconv.Itoa(port))), 0o600)
	if err != nil {
		return server{}, 0, err
	}
	output := &bytes.Buffer{}
	cmd := exec.CommandContext(ctx, program, "-config", withPort)
	cmd.Stdout, cmd.Stderr = output, output
	began := time.Now()
	if err := cmd.Start(); err != nil {
		return server{}, 0, err
	}
	// ended is closed when the server has ended, with why in waited: an end before it was ready is an error, one after
	// stop is what was asked for.
	ended := make(chan struct{})
	var waited error
	go func() {
		waited = cmd.Wait()
		close(ended)
	}()
	stop := func() {
		_ = cmd.Process.Signal(os.Interrupt)
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			<-ended
		}
	}
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	client := &http.Client{Timeout: time.Second}
	for {
		select {
		case <-ended:
			name := filepath.Base(config)
			return server{}, 0, fmt.Errorf("%s ended before it was ready: %w\n%s", name, waited, output)
		default:
		}
		if answersReady(ctx, client, base+ready, host) {
			took := time.Since(began)
			return server{base: base, stop: stop, output: output}, took, nil
		}
		if time.Since(began) > time.Minute {
			stop()
			return server{}, 0, fmt.Errorf("%s was not ready after a minute:\n%s", filepath.Base(config), output)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// answersReady says whether target answers 200.
func answersReady(ctx context.Context, client *http.Client, target, host string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return false
	}
	if host != "" {
		req.Host = host
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// medianStart is the median of how long the server takes to be ready, in milliseconds, over starts starts.
func medianStart(ctx context.Context, program, config, ready, host string) (float64, error) {
	var times []float64
	for range starts {
		srv, took, err := startTimed(ctx, program, config, ready, host)
		if err != nil {
			return 0, err
		}
		srv.stop()
		times = append(times, milliseconds(took))
	}
	return median(times), nil
}

// medianAnswer is the median of how long the live server takes to answer target on the demo site, in milliseconds:
// from the request until the whole body has come.
func medianAnswer(ctx context.Context, target string) (float64, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	var times []float64
	for i := range warmUp + asked {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return 0, err
		}
		req.Host = demoHost
		began := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		_, err = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		took := time.Since(began)
		if err != nil {
			return 0, err
		}
		if resp.StatusCode != http.StatusOK {
			return 0, fmt.Errorf("answered %d", resp.StatusCode)
		}
		if i >= warmUp {
			times = append(times, milliseconds(took))
		}
	}
	return median(times), nil
}

// publish publishes everything the editorial server at base has, as the first release.
func publish(ctx context.Context, base string) error {
	body := strings.NewReader(`{"message":"the budgets"}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/_camus/api/publish", body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	answer, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("publishing answered %d: %s", resp.StatusCode, answer)
	}
	return nil
}

// ---- Helpers -----------------------------------------------------------------------------------------------------

func freePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = listener.Close() }()
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("no TCP address")
	}
	return addr.Port, nil
}

func gitOutput(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

func appendTo(path, text string) error {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the summary of the job
	if err != nil {
		return err
	}
	if _, err := file.WriteString(text); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func milliseconds(took time.Duration) float64 { return float64(took.Microseconds()) / 1000 }

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	middle := len(sorted) / 2
	if len(sorted)%2 == 0 {
		return (sorted[middle-1] + sorted[middle]) / 2
	}
	return sorted[middle]
}

func sortedNames(values map[string]float64) []string {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
