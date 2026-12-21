package app

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/objectstore/s3test"
)

func cli(t *testing.T, dir, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := runUser(append(args, "-dir", dir), strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

func TestUserCommands(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "auth")

	if code, out, _ := cli(t, dir, "", "list"); code != 0 || !strings.Contains(out, "no accounts yet") {
		t.Errorf("empty: %d %s", code, out)
	}
	// account with a generated one-time password
	code, out, errs := cli(t, dir, "", "add", "Rosa", "-role", "admin", "-display", "Rosa Root")
	match := regexp.MustCompile(`One-time password \(shown only now\): (\S+)`).FindStringSubmatch(out)
	if code != 0 || match == nil || !strings.Contains(out, "roles: admin") {
		t.Fatalf("add: %d %s %s", code, out, errs)
	}
	svc, err := auth.NewService(auth.Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := svc.Store.Get("rosa")
	if !u.MustChangePassword || !auth.VerifyPassword(u.PasswordHash, match[1]) || u.DisplayName != "Rosa Root" {
		t.Errorf("generated password: %+v", u)
	}
	// Password from stdin; options and name in any order
	if code, out, errs := cli(t, dir, "a long password\n", "add", "-role", "editor,publisher", "emil", "-password-stdin"); code != 0 || strings.Contains(out, "One-time password") {
		t.Fatalf("add stdin: %d %s %s", code, out, errs)
	}
	e, _ := svc.Store.Get("emil")
	if e.MustChangePassword || !auth.VerifyPassword(e.PasswordHash, "a long password") || strings.Join(e.Roles, ",") != "editor,publisher" {
		t.Errorf("%+v", e)
	}
	if code, _, errs := cli(t, dir, "short\n", "add", "weak", "-password-stdin"); code != 1 || !strings.Contains(errs, "at least 10 characters") {
		t.Errorf("weak: %d %s", code, errs)
	}
	if code, _, errs := cli(t, dir, "", "add", "-password-stdin", "no-pw"); code != 1 || !strings.Contains(errs, "no password") {
		t.Errorf("empty stdin: %d %s", code, errs)
	}
	if code, _, errs := cli(t, dir, "a long password\n", "add", "emil", "-password-stdin"); code != 1 || !strings.Contains(errs, "already taken") {
		t.Errorf("duplicate: %d %s", code, errs)
	}
	if code, out, _ := cli(t, dir, "", "list"); code != 0 || !strings.Contains(out, "rosa") || !strings.Contains(out, "must change password") || !strings.Contains(out, "emil") || !strings.Contains(out, "editor,publisher") {
		t.Errorf("list: %s", out)
	}
	// Roles, locking, password, deleting
	if code, out, _ := cli(t, dir, "", "roles", "emil", "editor"); code != 0 || !strings.Contains(out, "editor") || strings.Contains(out, "publisher") {
		t.Errorf("roles: %d %s", code, out)
	}
	if code, out, _ := cli(t, dir, "", "disable", "emil"); code != 0 || !strings.Contains(out, "locked") {
		t.Errorf("disable: %d %s", code, out)
	}
	if code, out, _ := cli(t, dir, "", "list"); !strings.Contains(out, "locked") {
		t.Errorf("list shows the lock: %d %s", code, out)
	}
	if code, _, _ := cli(t, dir, "", "enable", "emil"); code != 0 {
		t.Error("enable")
	}
	if code, out, _ := cli(t, dir, "another long password\n", "passwd", "emil", "-password-stdin"); code != 0 || !strings.Contains(out, "changed") {
		t.Errorf("passwd: %d %s", code, out)
	}
	if code, out, _ := cli(t, dir, "", "passwd", "emil"); code != 0 || !strings.Contains(out, "One-time password for") {
		t.Errorf("passwd without a password prints a one-time password: %d %s", code, out)
	}
	if code, _, errs := cli(t, dir, "", "passwd", "nobody"); code != 1 || !strings.Contains(errs, "does not exist") {
		t.Errorf("unknown: %d %s", code, errs)
	}
	// The last administrator stays, in the terminal as well.
	for _, args := range [][]string{{"delete", "rosa"}, {"disable", "rosa"}, {"roles", "rosa", "editor"}} {
		if code, _, errs := cli(t, dir, "", args...); code != 1 || !strings.Contains(errs, "active administrator must remain") {
			t.Errorf("%v: %d %s", args, code, errs)
		}
	}
	if code, _, _ := cli(t, dir, "", "delete", "emil"); code != 0 {
		t.Error("delete")
	}
	// Calls: help, an unknown command, missing names
	if code, out, _ := runUserStr("help"); code != 0 || !strings.Contains(out, "camus user add") {
		t.Errorf("help: %d", code)
	}
	if code, _, errs := cli(t, dir, "", "umbenennen", "x"); code != 2 || !strings.Contains(errs, "Unknown command") {
		t.Errorf("unknown command: %d", code)
	}
	for _, args := range [][]string{{"add"}, {"delete"}, {"roles", "rosa"}, {"disable"}} {
		if code, _, _ := cli(t, dir, "", args...); code != 2 {
			t.Errorf("%v: usage error expected, got %d", args, code)
		}
	}
	if code, _, _ := cli(t, dir, "x", "add", "a", "-password-stdin", "-generate"); code != 1 {
		t.Error("exclusive options")
	}
}

func runUserStr(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := runUser(args, strings.NewReader(""), &out, &errb)
	return code, out.String(), errb.String()
}

func TestUserCommandsForAccountsOfProviders(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "auth")
	// an invitation: no password, the name from the address
	code, out, errs := cli(t, dir, "", "add", "-provider", "google", "-email", "Anna.Berg@example.org", "-role", "editor")
	if code != 0 || !strings.Contains(out, `Account "anna.berg" created (roles: editor)`) || !strings.Contains(out, "first sign-in with anna.berg@example.org links it") ||
		strings.Contains(out, "One-time password") {
		t.Fatalf("add: %d %s %s", code, out, errs)
	}
	if code, _, errs := cli(t, dir, "", "add", "-provider", "google", "emil"); code != 1 || !strings.Contains(errs, "needs an e-mail address") {
		t.Errorf("without an address: %d %s", code, errs)
	}
	if code, _, errs := cli(t, dir, "a long password\n", "add", "emil", "-provider", "google", "-email", "emil@example.org", "-password-stdin"); code != 1 || !strings.Contains(errs, "has no password") {
		t.Errorf("with a password: %d %s", code, errs)
	}
	if code, _, errs := cli(t, dir, "", "add", "-provider", "password", "-email", "emil@example.org"); code != 1 || !strings.Contains(errs, "the password is no provider") {
		t.Errorf("password as provider: %d %s", code, errs)
	}
	if code, _, _ := cli(t, dir, "", "add", "rosa", "-role", "admin", "-email", "rosa@example.org"); code != 0 {
		t.Fatal("add rosa")
	}
	if code, out, _ := cli(t, dir, "", "list"); code != 0 || !strings.Contains(out, "anna.berg <anna.berg@example.org>") || !strings.Contains(out, "sign-in: google (invited)") ||
		!strings.Contains(out, "rosa <rosa@example.org>") || !strings.Contains(out, "sign-in: password") {
		t.Errorf("list: %s", out)
	}
	// the providers and the address of an account
	if code, out, errs := cli(t, dir, "", "providers", "rosa", "google,sso"); code != 0 || !strings.Contains(out, "password, google (invited), sso (invited)") {
		t.Errorf("providers: %d %s %s", code, out, errs)
	}
	if code, out, _ := cli(t, dir, "", "providers", "rosa", ""); code != 0 || !strings.Contains(out, `"rosa" signs in with: password`) {
		t.Errorf("no providers: %d %s", code, out)
	}
	if code, out, _ := cli(t, dir, "", "email", "rosa", "Rosa.Root@example.org"); code != 0 || !strings.Contains(out, "rosa.root@example.org") {
		t.Errorf("email: %d %s", code, out)
	}
	if code, _, errs := cli(t, dir, "", "email", "rosa", "anna.berg@example.org"); code != 1 || !strings.Contains(errs, "Another account has this e-mail address") {
		t.Errorf("taken address: %d %s", code, errs)
	}
	if code, out, _ := cli(t, dir, "", "email", "rosa", ""); code != 0 || !strings.Contains(out, "has no e-mail address now") {
		t.Errorf("no address: %d %s", code, out)
	}
	// with a configuration, only its providers
	cfg := filepath.Join(t.TempDir(), "camus.yaml")
	t.Setenv("CAMUS_TEST_SECRET", "x")
	if err := os.WriteFile(cfg, []byte("mode: editorial\nmounts: [{path: /sites, driver: mem}]\npublish: {dir: "+t.TempDir()+"}\n"+
		"authz:\n  local: {dir: "+dir+"}\n  providers: [{name: google, type: google, client_id: x, client_secret_env: CAMUS_TEST_SECRET}]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runUser([]string{"providers", "rosa", "sso", "-config", cfg}, strings.NewReader(""), &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), `has no provider "sso"`) {
		t.Errorf("unknown provider: %d %s", code, stderr.String())
	}
	if code, _, _ := cli(t, dir, "", "email", "rosa", "rosa@example.org"); code != 0 {
		t.Fatal("email")
	}
	stdout.Reset()
	if code := runUser([]string{"providers", "rosa", "google", "-config", cfg}, strings.NewReader(""), &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "google (invited)") {
		t.Errorf("configured provider: %d %s %s", code, stdout.String(), stderr.String())
	}
}

// The commands work on the accounts in a bucket as on those in a directory (authz.local.dir s3://…).
func TestUserCommandsOnAccountsInABucket(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_REGION", "us-east-1")
	server := s3test.New(t)
	dir := t.TempDir()
	config := filepath.Join(dir, "camus.yaml")
	if err := os.WriteFile(config, []byte("publish: {dir: \""+filepath.Join(dir, "releases")+"\"}\n"+
		"mounts: [{path: /sites, driver: fs, dir: \""+filepath.Join(dir, "sites")+"\"}]\n"+
		"authz: {local: {dir: \"s3://camus/auth\"}}\ns3: {endpoint: \""+server.URL+"\", path_style: true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	user := func(stdin string, args ...string) (int, string, string) {
		var out, errb bytes.Buffer
		code := runUser(append(args, "-config", config), strings.NewReader(stdin), &out, &errb)
		return code, out.String(), errb.String()
	}
	if code, out, errs := user("a good password\n", "add", "rosa", "-role", "admin", "-password-stdin"); code != 0 || !strings.Contains(out, `Account "rosa" created`) {
		t.Fatalf("add: %d %s %s", code, out, errs)
	}
	if code, out, errs := user("", "list"); code != 0 || !strings.Contains(out, "rosa") {
		t.Errorf("list: %d %s %s", code, out, errs)
	}
	if keys := server.Keys("camus"); !slices.Contains(keys, "auth/users.json") {
		t.Errorf("the accounts are not in the bucket: %v", keys)
	}
}
