package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A secret comes from a file or the environment, one of them; the end of the line a file has does not count.
func TestASecretComesFromAFileOrTheEnvironment(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "token")
	if err := os.WriteFile(file, []byte("from-the-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CAMUS_TEST_SECRET", " from-the-environment ")
	t.Setenv("CAMUS_TEST_EMPTY", "")

	for _, test := range []struct {
		env, file, want, err string
	}{
		{file: file, want: "from-the-file"},
		{env: "CAMUS_TEST_SECRET", want: "from-the-environment"},
		{},
		{env: "CAMUS_TEST_SECRET", file: file, err: "x.token_env and x.token_file exclude each other"},
		{env: "CAMUS_TEST_EMPTY", err: "x.token_env: the environment variable CAMUS_TEST_EMPTY is empty or not set"},
		{file: empty, err: "x.token_file: " + empty + " is empty"},
		{file: filepath.Join(dir, "missing"), err: "x.token_file: open"},
	} {
		got, err := Secret("x.token", test.env, test.file)
		if test.err == "" && (err != nil || got != test.want) || test.err != "" && (err == nil || !strings.Contains(err.Error(), test.err)) {
			t.Errorf("%+v: got %q, %v", test, got, err)
		}
	}

	for _, test := range []struct {
		env, file string
		required  bool
		err       string
	}{
		{env: "CAMUS_TEST_SECRET", required: true},
		{file: "/run/secrets/token", required: true},
		{},
		{required: true, err: "x.token: required, from a file (x.token_file) or the environment (x.token_env)"},
		{env: "A", file: "/b", err: "exclude each other"},
		{env: "NOT A NAME", err: `x.token_env: "NOT A NAME" is no name of an environment variable`},
	} {
		if err := CheckSecret("x.token", test.env, test.file, test.required); test.err == "" && err != nil ||
			test.err != "" && (err == nil || !strings.Contains(err.Error(), test.err)) {
			t.Errorf("%+v: %v", test, err)
		}
	}
}

// The settings of the secrets: the token of the notices and of a plugin, the password of the mail server, the key of
// ACME; a password in the configuration itself is no setting.
func TestTheSecretsOfTheConfiguration(t *testing.T) {
	const live = "mode: live\npublish: {dir: /tmp/releases}\n"
	const editorial = "mode: editorial\npublish: {dir: ./data/releases}\nmounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n"
	for yaml, want := range map[string]string{
		live + "live: {notify: {listen: ':8081', token_file: /run/secrets/notify}}":                     "",
		live + "live: {notify: {listen: ':8081'}}":                                                      "live.notify.token: required",
		live + "live: {notify: {listen: ':8081', token_file: /a, token_env: B}}":                        "exclude each other",
		live + "mail: {smtp: {host: smtp.example, username: camus, password_file: /run/secrets/smtp}}":  "",
		live + "mail: {smtp: {host: smtp.example, password_env: CAMUS_SMTP_PASSWORD}}":                  "a password without username",
		live + "mail: {smtp: {host: smtp.example, username: camus}}":                                    "mail.smtp.password: required",
		live + "mail: {smtp: {host: smtp.example}}":                                                     "",
		live + "mail: {smtp: {host: smtp.example, username: camus, password: secret}}":                  "unknown field",
		live + "tls: {acme: {accept_terms: true, eab: {key_id: kid-1, hmac_file: /run/secrets/eab}}}":   "",
		live + "tls: {acme: {accept_terms: true, eab: {hmac_file: /run/secrets/eab}}}":                  "an HMAC key without key_id",
		editorial + "plugins: {jobs: {url: 'https://jobs.svc', token_file: /run/secrets/jobs}}":         "",
		editorial + "plugins: {jobs: {exec: /usr/local/bin/camus-jobs, token_file: /run/secrets/jobs}}": "token_file and token_env are for a plugin at an url",
	} {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		if err := os.WriteFile(file, []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Load(file, "")
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: want %q, got %v", yaml, want, err)
		}
	}
}
