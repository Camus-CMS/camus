package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/objectstore"
)

// setupLocalAuth switches the built-in login on: user file and session key in the data directory, or in a bucket
// (bucket, see OpenAccounts), the providers of authz.providers, login pages and endpoints on the mux, redirection of
// browsers that are not signed in to the login page. If there is no account yet, the link for the setup is in the log
// (or CAMUS_ADMIN_USER/CAMUS_ADMIN_PASSWORD create the first administrator).
func setupLocalAuth(
	cfg *config.Config, log *slog.Logger, mux *http.ServeMux, rec audit.Recorder, policy auth.SignInPolicy,
	bucket objectstore.Remote,
) (*auth.Service, error) {
	local := cfg.Authz.Local
	dir := AccountsDir(cfg)
	ttl, idle, err := local.Sessions()
	if err != nil {
		return nil, err
	}
	tokens, tokenTTL, err := local.Tokens()
	if err != nil {
		return nil, err
	}
	svc, err := auth.NewService(
		auth.Config{
			Dir:            dir,
			Bucket:         bucket,
			SessionTTL:     ttl,
			SessionIdle:    idle,
			CookieSecure:   local.CookieSecure,
			TrustForwarded: cfg.TrustForwardedHost,
			Log:            log,
			Audit:          rec,
			SecondFactor:   local.SecondFactor,
			Policy:         policy,
			NoTokens:       !tokens,
			TokenTTL:       tokenTTL,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("authz.local: %w", err)
	}
	admin, password, err := firstAdministrator()
	if err != nil {
		return nil, err
	}
	if err := svc.Bootstrap(context.Background(), admin, password); err != nil {
		return nil, err
	}
	if err := svc.AddProviders(cfg.Authz.Providers); err != nil {
		return nil, err
	}
	cfg.Authz.Authenticators = append(cfg.Authz.Authenticators, svc)
	cfg.Authz.Login = func(*http.Request) string { return auth.LoginPath }
	svc.Register(mux)
	if tok := svc.SetupToken(); tok != "" {
		// The address of the editorial UI as its people open it, where editorial.url says it; else that of listen.
		base := cfg.EditorialURL()
		if base == "" || cfg.Mode != config.ModeEditorial {
			host, scheme := cfg.Listen, "http://"
			if strings.HasPrefix(host, ":") {
				host = "localhost" + host
			}
			if cfg.TLS.On() {
				scheme = "https://"
			}
			base = scheme + host
		}
		log.Warn(
			"first start: there is no user yet. Create the first administrator at "+
				base+"/_camus/setup?token="+tok+
				" (or set CAMUS_ADMIN_USER and CAMUS_ADMIN_PASSWORD, or run: camus user add <name> --role admin)",
			"user_file",
			dir,
		)
	}
	return svc, nil
}

// AccountsDir is where the accounts of the built-in login lie (authz.local.dir): a directory, or a bucket.
func AccountsDir(cfg *config.Config) string {
	if cfg.Authz.Local.Dir == "" {
		return "./data/auth"
	}
	return cfg.Authz.Local.Dir
}

// OpenAccounts opens the bucket of the accounts of the built-in login where location is one (s3://…, azblob://…,
// gs://…; nil for a directory): for the server, and for the commands that work on the accounts without it (camus user).
func OpenAccounts(ctx context.Context, cfg *config.Config, location string) (objectstore.Remote, error) {
	parsed, err := objectstore.ParseLocation(location)
	if err != nil {
		return nil, fmt.Errorf("authz.local.dir: %w", err)
	}
	if !parsed.IsBucket() {
		return nil, nil
	}
	bucket, err := (&stores{cfg: cfg, services: cfg.BucketServices()}).remote(ctx, "accounts", parsed)
	if err != nil {
		return nil, fmt.Errorf("authz.local.dir: %w", err)
	}
	return bucket, nil
}

// firstAdministrator is the first administrator the environment names, for a start without any account:
// CAMUS_ADMIN_USER, with the password in CAMUS_ADMIN_PASSWORD or in the file CAMUS_ADMIN_PASSWORD_FILE names.
func firstAdministrator() (user, password string, err error) {
	user, password = os.Getenv("CAMUS_ADMIN_USER"), os.Getenv("CAMUS_ADMIN_PASSWORD")
	file := os.Getenv("CAMUS_ADMIN_PASSWORD_FILE")
	switch {
	case file != "" && password != "":
		return "", "", errors.New("CAMUS_ADMIN_PASSWORD and CAMUS_ADMIN_PASSWORD_FILE exclude each other")
	case file != "":
		b, err := os.ReadFile(file) //nolint:gosec // G703: the file the operator names (CAMUS_ADMIN_PASSWORD_FILE)
		if err != nil {
			return "", "", fmt.Errorf("CAMUS_ADMIN_PASSWORD_FILE: %w", err)
		}
		password = strings.TrimRight(string(b), "\r\n") // the password as it is, but the end of the line
	}
	return user, password, nil
}
