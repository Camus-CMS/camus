package config

import (
	"strings"
	"testing"
)

// The connections of a configuration: its ports and the addresses it connects to, each with whether it goes over TLS.
func TestTheConnectionsOfAConfiguration(t *testing.T) {
	t.Setenv("AWS_ENDPOINT_URL_S3", "http://minio.internal:9000")
	t.Setenv("AWS_ENDPOINT_URL", "")
	t.Setenv("STORAGE_EMULATOR_HOST", "")
	cfg, err := loadText(t, `mode: editorial
listen: ":8443"
publish: {dir: ./data/releases}
mounts:
  - {path: /sites, driver: fs, dir: ./content/sites}
tls: {certs: [{cert: /a.pem, key: /a.key}], redirect_listen: ":80"}
live:
  listen: ":443"
  notify:
    servers: [https://camus-live-notify:8081]
    token_env: CAMUS_NOTIFY_TOKEN
    tls: {cert: /e.pem, key: /e.key, ca: /ca.pem}
mail: {smtp: {host: mail.example.org, tls: none}}
s3: {endpoint: "https://s3.example.org"}
catalog: {sources: [{url: "http://catalog.example.org/packages.json", keys: {k: "MCowBQYDK2VwAyEAGb9ECWmEzf6FQbrBZ9w7lshQhqowtrbLDFw4rXAxZuE="}}]}
plugins:
  jobs: {url: "http://localhost:9301"}
  socket: {url: "unix:/run/plugins/x.sock"}
`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range cfg.Connections() {
		got = append(got, c.Key+" "+c.Address+" "+flags(c))
	}
	want := []string{
		"listen :8443 listen tls",
		"live.listen :443 listen tls",
		"live.notify.servers[0] https://camus-live-notify:8081 tls mutual",
		"tls.redirect_listen :80 listen redirect",
		"mail.smtp mail.example.org:25 plain",
		"s3.endpoint https://s3.example.org tls",
		"$AWS_ENDPOINT_URL_S3 http://minio.internal:9000 plain",
		"catalog.sources[0].url http://catalog.example.org/packages.json plain",
		"plugins.jobs.url http://localhost:9301 plain",
	}
	if strings.Join(got[:len(want)], "\n") != strings.Join(want, "\n") {
		t.Errorf("the connections:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	cfg, err = loadText(t, "mode: live\npublish: {dir: /tmp/releases}\n"+
		"live: {notify: {listen: \":8081\", token_env: CAMUS_NOTIFY_TOKEN, tls: {cert: /l.pem, key: /l.key, ca: /ca.pem}}}\n")
	if err != nil {
		t.Fatal(err)
	}
	if c := cfg.Connections(); len(c) < 2 || flags(c[0]) != "listen plain" || c[1].Key != "live.notify.listen" ||
		flags(c[1]) != "listen tls mutual" {
		t.Errorf("a live server: %+v", c)
	}
}

func flags(connection Connection) string {
	var out []string
	if connection.Listen {
		out = append(out, "listen")
	}
	switch {
	case connection.Redirect:
		out = append(out, "redirect")
	case connection.TLS:
		out = append(out, "tls")
	default:
		out = append(out, "plain")
	}
	if connection.Mutual {
		out = append(out, "mutual")
	}
	return strings.Join(out, " ")
}
