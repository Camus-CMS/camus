package config

import (
	"strings"
	"testing"
	"time"
)

// The replicas standing by work for the leader: one takes work on a port of its own, the leader finds them at the
// addresses it names, both with a token from a file or the environment, over TLS where they say so.
func TestTheReplicasThatWorkForTheLeader(t *testing.T) {
	load := func(workers string) (*Config, error) {
		return loadText(t, "mode: editorial\nlisten: \":8080\"\npublish: {dir: ./data/releases}\n"+
			"mounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n"+
			"editorial: {leader: {lease: camus-editorial, service: camus-editorial}, workers: "+workers+"}\n")
	}
	t.Setenv("CAMUS_TEST_WORK", "s3cret")
	cfg, err := load(`{listen: ":8082", servers: ["http://camus-editorial-workers:8082"], token_env: CAMUS_TEST_WORK}`)
	if err != nil {
		t.Fatal(err)
	}
	workers := cfg.Editorial.Workers
	if token, err := workers.Token(); token != "s3cret" || err != nil || workers.WorkTimeout() != 2*time.Minute ||
		!workers.On() {
		t.Fatalf("the work: %+v %q %v", workers, token, err)
	}
	for _, good := range []string{
		`{servers: ["https://camus-editorial-workers:8082"], token_file: /run/token, timeout: 5m, tls: {ca: /ca.pem}}`,
		`{listen: ":8082", token_env: T, tls: {cert: /c.pem, key: /c.key, ca: /ca.pem}}`,
		`{}`,
	} {
		if _, err := load(good); err != nil {
			t.Errorf("%s: %v", good, err)
		}
	}
	for bad, says := range map[string]string{
		`{listen: ":8082"}`:                                            "required",
		`{listen: ":8080", token_env: T}`:                              "the port 8080 is that of listen",
		`{listen: "8082", token_env: T}`:                               "editorial.workers.listen",
		`{servers: ["camus-editorial-workers:8082"], token_env: T}`:    "no address of http",
		`{servers: ["http://w:8082/v1"], token_env: T}`:                "ends with its port",
		`{servers: ["http://w:8082"], token_env: T, timeout: soon}`:    "no duration",
		`{servers: ["http://w:8082"], token_env: T, tls: {ca: /ca}}`:   "goes without TLS",
		`{listen: ":8082", token_env: T, tls: {cert: /c.pem}}`:         "cert and key",
		`{listen: ":8082", token_env: T, tls: {ca: /ca.pem}}`:          "with cert and key of its own",
		`{servers: ["http://w:8082"], token_env: T, token_file: /t}`:   "exclude each other",
		`{listen: ":8082", servers: ["http://w"], token_env: "1 2 3"}`: "no name of an environment variable",
	} {
		if _, err := load(bad); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want %q", bad, err, says)
		}
	}
	// only a replica that stands by takes work
	if _, err := loadText(t, "mode: editorial\npublish: {dir: ./data/releases}\n"+
		"mounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n"+
		"editorial: {workers: {listen: \":8082\", token_env: T}}\n"); err == nil ||
		!strings.Contains(err.Error(), "needs editorial.leader") {
		t.Errorf("without a leader: %v", err)
	}

	cfg, err = load(`{listen: ":8082", servers: ["https://camus-editorial-workers:8082"], token_env: T,
		tls: {cert: /c.pem, key: /c.key, ca: /ca.pem}}`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range cfg.Connections() {
		if strings.HasPrefix(c.Key, "editorial.workers") {
			got = append(got, c.Key+" "+c.Address+" "+flags(c))
		}
	}
	if want := "editorial.workers.listen :8082 listen tls mutual\n" +
		"editorial.workers.servers[0] https://camus-editorial-workers:8082 tls mutual"; strings.Join(got, "\n") != want {
		t.Errorf("the connections:\n%s", strings.Join(got, "\n"))
	}
}
