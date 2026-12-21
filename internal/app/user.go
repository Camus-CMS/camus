package app

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/server"
)

const userUsage = `User management of the built-in login

  camus user list
  camus user add <name> [-role admin,editor] [-display "Display name"] [-email address] [-password-stdin | -generate]
  camus user add [<name>] -provider <provider> -email <address> [-role …] [-display …]
  camus user passwd <name> [-password-stdin | -generate] [-must-change]
  camus user roles <name> <role,role,…>
  camus user email <name> <address>
  camus user providers <name> <provider,provider,…>
  camus user reset-second-factor <name>
  camus user disable <name>
  camus user enable <name>
  camus user delete <name>

Common options:
  -config <file>    the configuration that names the data directory (authz.local.dir; env CAMUS_CONFIG)
  -dir <folder>     the data directory itself (default ./data/auth), or a bucket (s3://…, azblob://…, gs://…)

A password is never given on the command line (it would show in the process list and the shell history): with
-password-stdin it comes from standard input (one line), otherwise a one-time password is generated and shown once,
which the user has to change at the first login. A running server takes the changes at once.
Roles: editor (content), publisher (publishing), auditor (audit server), admin (everything, users and themes too).

Providers are the further ways of signing in of authz.providers (google, say). An account added with -provider has no
password: it is an invitation, and the first sign-in through the provider with the e-mail address links it (without a
name, the name comes from the address). "providers" sets the providers of an account; one that is new waits for the
first sign-in the same way, one that is left out loses its link ("" for none).

reset-second-factor takes away the second factors of an account, its authenticator app and its passkeys (for a phone
or a key that was lost), and ends its sessions; where the account needs one, it sets up a new one at its next sign-in.
`

// runUser runs "camus user …" and returns the exit code (0 ok, 1 error, 2 wrong usage).
func runUser(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "-help" || args[0] == "help" {
		fmt.Fprint(stdout, userUsage)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	cmd := &userCommand{name: args[0], stdin: stdin, stdout: stdout, stderr: stderr}
	if !cmd.parse(args[1:]) {
		return 2
	}
	run, known := userCommands[cmd.name]
	if !known {
		fmt.Fprintf(stderr, "Unknown command %q.\n\n", cmd.name)
		return cmd.usage()
	}
	if cmd.passwordStdin && cmd.generate {
		return cmd.fail("-password-stdin and -generate exclude each other")
	}
	if code := cmd.open(); code != 0 {
		return code
	}
	if cmd.name == "list" {
		return run(cmd)
	}
	target := map[string]string{}
	if len(cmd.names) > 0 {
		target["user"] = auth.NormalizeUsername(cmd.names[0])
	}
	// what it changes is recorded as the audit events of the user management (see auth.Store.Audit)
	return audited(cmd.ctx, cmd.rec, map[string]any{"command": "user " + cmd.name}, target,
		func(ctx context.Context) int {
			cmd.ctx = ctx
			return run(cmd)
		})
}

// userCommands are the subcommands of "camus user", each with what it does.
var userCommands = map[string]func(c *userCommand) int{
	"list":                (*userCommand).list,
	"add":                 (*userCommand).add,
	"passwd":              (*userCommand).passwd,
	"roles":               (*userCommand).roles,
	"email":               (*userCommand).email,
	"providers":           (*userCommand).providers,
	"reset-second-factor": (*userCommand).resetSecondFactor,
	"disable":             func(c *userCommand) int { return c.setDisabled(true) },
	"enable":              func(c *userCommand) int { return c.setDisabled(false) },
	"delete":              (*userCommand).delete,
}

// userCommand is one call of "camus user": the subcommand with its options and names, where it reads and writes, and
// the user management it works on.
type userCommand struct {
	name                 string
	config, dir          string
	roleList, display    string
	emailAddress         string
	provider             string
	passwordStdin        bool
	generate, mustChange bool
	names                []string
	stdin                io.Reader
	stdout, stderr       io.Writer
	svc                  *auth.Service
	// configured: the names of authz.providers, when there is a configuration (nil: none to check against)
	configured map[string]bool
	// ctx is the context of the command (see audited), rec where its audit events go
	ctx context.Context
	rec audit.Recorder
}

// parse reads the options and names; they may be mixed ("add anna -role admin" and "add -role admin anna" both work).
func (c *userCommand) parse(args []string) bool {
	fs := flag.NewFlagSet("user "+c.name, flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	defaultConfig := os.Getenv("CAMUS_CONFIG")
	if defaultConfig == "" {
		defaultConfig = "camus.yaml"
	}
	fs.StringVar(&c.config, "config", defaultConfig, "")
	fs.StringVar(&c.dir, "dir", "", "")
	fs.StringVar(&c.roleList, "role", "", "")
	fs.StringVar(&c.display, "display", "", "")
	fs.StringVar(&c.emailAddress, "email", "", "")
	fs.StringVar(&c.provider, "provider", "", "")
	fs.BoolVar(&c.passwordStdin, "password-stdin", false, "")
	fs.BoolVar(&c.generate, "generate", false, "")
	fs.BoolVar(&c.mustChange, "must-change", false, "")
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return false
		}
		args = fs.Args()
		if len(args) > 0 {
			c.names, args = append(c.names, args[0]), args[1:]
		}
	}
	return true
}

// open opens the user management: in -dir, else in the directory the configuration names, else in ./data/auth. The
// providers of the configuration are the ones accounts may be linked to.
func (c *userCommand) open() int {
	cfg, err := config.Load(c.config, "editorial")
	switch {
	case err == nil:
		c.configured = map[string]bool{}
		for _, p := range cfg.Authz.Providers {
			c.configured[p.Name] = true
		}
	case c.dir == "" && !errors.Is(err, os.ErrNotExist):
		return c.fail("configuration %s: %v", c.config, err)
	}
	dir := c.dir
	if dir == "" {
		dir = "./data/auth"
		if cfg != nil && cfg.Authz.Local.Dir != "" {
			dir = cfg.Authz.Local.Dir
		}
	}
	if cfg == nil {
		cfg = &config.Config{Mode: config.ModeEditorial}
	}
	quiet := slog.New(slog.DiscardHandler) // a command of the terminal has no log of its own
	c.ctx = context.Background()
	if c.rec, err = audit.Open(c.ctx, cfg, quiet); err != nil {
		return c.fail("audit: %v", err)
	}
	bucket, err := server.OpenAccounts(c.ctx, cfg, dir)
	if err != nil {
		return c.fail("%v", err)
	}
	svc, err := auth.NewService(auth.Config{Dir: dir, Bucket: bucket, Log: quiet, Audit: c.rec})
	if err != nil {
		return c.fail("%v", err)
	}
	c.svc = svc
	return 0
}

func (c *userCommand) fail(format string, a ...any) int {
	fmt.Fprintf(c.stderr, "Error: "+format+"\n", a...)
	return 1
}

func (c *userCommand) usage() int {
	fmt.Fprint(c.stderr, userUsage)
	return 2
}

// oneName returns the name the subcommand works on, if exactly one was given.
func (c *userCommand) oneName() (string, bool) {
	if len(c.names) != 1 {
		return "", false
	}
	return c.names[0], true
}

// readPassword reads the password from the first line of stdin (-password-stdin).
func (c *userCommand) readPassword() (string, error) {
	line, err := bufio.NewReader(c.stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", errors.New("no password on standard input")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func (c *userCommand) list() int {
	users := c.svc.Store.List()
	if len(users) == 0 {
		fmt.Fprintln(c.stdout, "There are no accounts yet. Create one: camus user add <name> -role admin")
		return 0
	}
	for _, user := range users {
		groups, roles := c.svc.Memberships(user)
		state := "active"
		switch {
		case user.Disabled:
			state = "locked"
		case user.MustChangePassword:
			state = "must change password"
		case len(roles) == 0:
			state = "waits for a role"
		}
		last := "never"
		if !user.LastLogin.IsZero() {
			last = user.LastLogin.Local().Format("2006-01-02 15:04")
		}
		account := user.Username
		if user.Email != "" {
			account += " <" + user.Email + ">"
		}
		if len(groups) == 0 {
			groups = []string{"-"}
		}
		fmt.Fprintf(c.stdout, "%-40s %-22s %-22s groups: %-20s sign-in: %-24s last login: %s\n",
			account, strings.Join(user.Roles, ","), state, strings.Join(groups, ","), signIns(user), last)
	}
	return 0
}

// signIns names how the account signs in: "password, google (invited)".
func signIns(user *auth.User) string {
	var ways []string
	switch {
	case user.HasPassword() && user.SecondFactor != nil:
		ways = append(ways, auth.PasswordProvider+" and app")
	case user.HasPassword():
		ways = append(ways, auth.PasswordProvider)
	}
	switch n := len(user.Passkeys); {
	case n == 1:
		ways = append(ways, "1 passkey")
	case n > 1:
		ways = append(ways, fmt.Sprintf("%d passkeys", n))
	}
	for _, id := range user.Identities {
		if id.Subject == "" {
			ways = append(ways, id.Provider+" (invited)")
		} else {
			ways = append(ways, id.Provider)
		}
	}
	return orNone(ways)
}

// checkProviders makes sure the names are providers of the configuration, if there is one to check against.
func (c *userCommand) checkProviders(names ...string) bool {
	for _, name := range names {
		if name == auth.PasswordProvider {
			c.fail("the password is no provider: an account has one when it was added without -provider")
			return false
		}
		if c.configured != nil && !c.configured[name] {
			c.fail("authz.providers of %s has no provider %q", c.config, name)
			return false
		}
	}
	return true
}

// add creates an account, with the password from stdin or else a one-time password it shows once, or one that signs in
// through a provider (an invitation, with -provider and -email).
func (c *userCommand) add() int {
	name, ok := c.oneName()
	if c.provider != "" {
		if len(c.names) > 1 {
			return c.usage()
		}
		if c.passwordStdin || c.generate || c.mustChange {
			return c.fail("an account with -provider has no password")
		}
		if !c.checkProviders(c.provider) {
			return 1
		}
	} else if !ok {
		return c.usage()
	}
	var password string
	if c.passwordStdin {
		var err error
		if password, err = c.readPassword(); err != nil {
			return c.fail("%v", err)
		}
	}
	user, oneTime, err := c.svc.CreateUser(c.ctx, "cli", auth.NewUser{
		Username:    name,
		DisplayName: c.display,
		Email:       c.emailAddress,
		Roles:       roleList(c.roleList),
		Password:    password,
		MustChange:  c.mustChange,
		Provider:    c.provider,
	})
	if err != nil {
		return c.fail("%s", describe(err))
	}
	fmt.Fprintf(c.stdout, "Account %q created (roles: %s).\n", user.Username, orNone(user.Roles))
	if c.provider != "" {
		fmt.Fprintf(c.stdout, "It signs in through %s: the first sign-in with %s links it.\n", c.provider, user.Email)
	}
	if oneTime != "" {
		fmt.Fprintf(c.stdout, "One-time password (shown only now): %s\n"+
			"It has to be changed at the first login.\n", oneTime)
	}
	return 0
}

// passwd sets the password from stdin, or else resets it to a one-time password it shows once.
func (c *userCommand) passwd() int {
	name, ok := c.oneName()
	if !ok {
		return c.usage()
	}
	if _, found := c.svc.Store.Get(name); !found {
		return c.fail("The account %q does not exist.", name)
	}
	if c.passwordStdin {
		password, err := c.readPassword()
		if err != nil {
			return c.fail("%v", err)
		}
		if err := c.svc.SetPassword(c.ctx, "cli", name, password, c.mustChange); err != nil {
			return c.fail("%s", describe(err))
		}
		fmt.Fprintf(c.stdout, "Password of %q changed. Its sessions have ended.\n", name)
		return 0
	}
	oneTime, err := c.svc.ResetPassword(c.ctx, "cli", name)
	if err != nil {
		return c.fail("%s", describe(err))
	}
	fmt.Fprintf(c.stdout, "One-time password for %q (shown only now): %s\n"+
		"It has to be changed at the next login; the sessions of the account have ended.\n", name, oneTime)
	return 0
}

func (c *userCommand) roles() int {
	if len(c.names) != 2 {
		return c.usage()
	}
	list := roleList(c.names[1])
	user, err := c.svc.UpdateUser(c.ctx, "", c.names[0], auth.UserUpdate{Roles: &list})
	if err != nil {
		return c.fail("%s", describe(err))
	}
	fmt.Fprintf(c.stdout, "Roles of %q: %s\n", user.Username, orNone(user.Roles))
	return 0
}

func (c *userCommand) email() int {
	if len(c.names) != 2 {
		return c.usage()
	}
	user, err := c.svc.UpdateUser(c.ctx, "", c.names[0], auth.UserUpdate{Email: &c.names[1]})
	if err != nil {
		return c.fail("%s", describe(err))
	}
	if user.Email == "" {
		fmt.Fprintf(c.stdout, "%q has no e-mail address now.\n", user.Username)
	} else {
		fmt.Fprintf(c.stdout, "E-mail address of %q: %s\n", user.Username, user.Email)
	}
	return 0
}

func (c *userCommand) providers() int {
	if len(c.names) != 2 {
		return c.usage()
	}
	list := roleList(c.names[1])
	if !c.checkProviders(list...) {
		return 1
	}
	user, err := c.svc.UpdateUser(c.ctx, "", c.names[0], auth.UserUpdate{Providers: &list})
	if err != nil {
		return c.fail("%s", describe(err))
	}
	fmt.Fprintf(c.stdout, "%q signs in with: %s\n", user.Username, signIns(user))
	return 0
}

func (c *userCommand) resetSecondFactor() int {
	name, ok := c.oneName()
	if !ok {
		return c.usage()
	}
	if err := c.svc.ResetSecondFactor(c.ctx, "cli", name); err != nil {
		return c.fail("%s", describe(err))
	}
	fmt.Fprintf(c.stdout, "The second factors of %q are taken away; its sessions have ended.\n", name)
	return 0
}

func (c *userCommand) setDisabled(off bool) int {
	name, ok := c.oneName()
	if !ok {
		return c.usage()
	}
	if _, err := c.svc.UpdateUser(c.ctx, "", name, auth.UserUpdate{Disabled: &off}); err != nil {
		return c.fail("%s", describe(err))
	}
	if off {
		fmt.Fprintf(c.stdout, "Account %q locked (its sessions have ended).\n", name)
	} else {
		fmt.Fprintf(c.stdout, "Account %q unlocked.\n", name)
	}
	return 0
}

func (c *userCommand) delete() int {
	name, ok := c.oneName()
	if !ok {
		return c.usage()
	}
	if err := c.svc.DeleteUser(c.ctx, "", name); err != nil {
		return c.fail("%s", describe(err))
	}
	fmt.Fprintf(c.stdout, "Account %q deleted.\n", name)
	return 0
}

// roleList reads "admin, editor" as a list of roles.
func roleList(s string) []string {
	var out []string
	for _, r := range strings.Split(s, ",") {
		if r = strings.TrimSpace(r); r != "" {
			out = append(out, r)
		}
	}
	return out
}

func orNone(r []string) string {
	if len(r) == 0 {
		return "none"
	}
	return strings.Join(r, ", ")
}

// describe turns errors of the user management into sentences a person can act on.
func describe(err error) string {
	switch {
	case errors.Is(err, auth.ErrNotFound):
		return "This account does not exist."
	case errors.Is(err, auth.ErrExists):
		return "This username is already taken."
	case errors.Is(err, auth.ErrEmailTaken):
		return "Another account has this e-mail address already."
	case errors.Is(err, auth.ErrLastAdmin):
		return "At least one active administrator must remain."
	case errors.Is(err, auth.ErrWeakPassword):
		return auth.PasswordMessage(err)
	}
	return err.Error()
}
