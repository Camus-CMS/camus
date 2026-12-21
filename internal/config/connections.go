package config

import (
	"net"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Connection is a port a server listens on, or an address it connects to, as the configuration or the environment
// names it: for an overview, and for a policy that wants every one encrypted (see server.RegisterTransportPolicy). A
// connection over a Unix socket, which stays on the machine, is none.
type Connection struct {
	// Key: where it is named: the key of the configuration (listen, mail.smtp, catalog.sources[0].url,
	// plugins.jobs.url) or, after a "$", the variable of the environment ($OTEL_EXPORTER_OTLP_ENDPOINT).
	Key string
	// Address: as it is named there (host:port, a URL), or where it leads by default.
	Address string
	// Listen: a port the server listens on; otherwise an address it connects to.
	Listen bool
	// TLS: the connection is encrypted with TLS (and its peer shows a certificate).
	TLS bool
	// Mutual: over TLS, where the client shows a certificate as well: on a port, the server asks every client for one
	// of its roots; on a connection, the server shows one when asked.
	Mutual bool
	// Redirect: plain HTTP that sends every request on to HTTPS, and takes nothing else (tls.redirect_listen).
	Redirect bool
}

var (
	connectionsMu sync.Mutex
	connections   []func(*Config) []Connection
)

// RegisterConnections makes list name further connections of a configuration: those of a section of a package
// (RegisterSection), or of an entry only a package reads (authz.providers), usually in its init function.
func RegisterConnections(list func(*Config) []Connection) {
	if list == nil {
		panic("config: RegisterConnections called without a function")
	}
	connectionsMu.Lock()
	defer connectionsMu.Unlock()
	connections = append(connections, list)
}

// Connections are the ports the server of the configuration listens on and the addresses it connects to, where they
// may go without TLS or the configuration names them: those of Camus, then those the packages registered. Where an
// address is left to its default of HTTPS (S3, Azure and Google, Let's Encrypt), it is not named.
func (c *Config) Connections() []Connection {
	tls := c.TLS.On()
	var out []Connection
	add := func(connection Connection) { out = append(out, connection) }
	add(Connection{Key: "listen", Address: c.Listen, Listen: true, TLS: tls})
	switch c.Mode {
	case ModeEditorial:
		if c.Live.Listen != "" {
			add(Connection{Key: "live.listen", Address: c.Live.Listen, Listen: true, TLS: tls})
		}
		notify := c.Live.Notify
		for i, server := range notify.Servers {
			secure := scheme(server) == "https"
			add(Connection{
				Key: "live.notify.servers[" + strconv.Itoa(i) + "]", Address: server, TLS: secure,
				Mutual: secure && notify.TLS.Cert != "",
			})
		}
		workers := c.Editorial.Workers
		if workers.Listen != "" {
			secure := workers.TLS.Cert != ""
			add(Connection{
				Key: "editorial.workers.listen", Address: workers.Listen, Listen: true, TLS: secure,
				Mutual: secure && workers.TLS.CA != "",
			})
		}
		for i, server := range workers.Servers {
			secure := scheme(server) == "https"
			add(Connection{
				Key: "editorial.workers.servers[" + strconv.Itoa(i) + "]", Address: server, TLS: secure,
				Mutual: secure && workers.TLS.Cert != "",
			})
		}
	case ModeLive:
		if notify := c.Live.Notify; notify.Listen != "" {
			secure := notify.TLS.Cert != ""
			add(Connection{
				Key: "live.notify.listen", Address: notify.Listen, Listen: true, TLS: secure,
				Mutual: secure && notify.TLS.CA != "",
			})
		}
	}
	if c.TLS.RedirectListen != "" {
		add(Connection{Key: "tls.redirect_listen", Address: c.TLS.RedirectListen, Listen: true, Redirect: true})
	}
	if c.TLS.ACME.Directory != "" {
		add(Connection{
			Key: "tls.acme.directory", Address: c.TLS.ACME.Directory,
			TLS: scheme(c.TLS.ACME.Directory) == "https",
		})
	}
	if smtp := c.Mail.SMTP; smtp.Host != "" {
		port := smtp.Port
		if port == 0 { // as package mail has it
			switch smtp.TLS {
			case "tls":
				port = 465
			case "none":
				port = 25
			default:
				port = 587
			}
		}
		add(Connection{
			Key: "mail.smtp", Address: net.JoinHostPort(smtp.Host, strconv.Itoa(port)),
			TLS: smtp.TLS != "none",
		})
	}
	for key, address := range map[string]string{
		"s3.endpoint": c.S3.Endpoint, "azure.endpoint": c.Azure.Endpoint,
		"gcs.endpoint": c.GCS.Endpoint,
	} {
		if address != "" {
			add(Connection{Key: key, Address: address, TLS: scheme(address) == "https"})
		}
	}
	// The SDKs of the clouds take further addresses from the environment.
	for _, name := range []string{"AWS_ENDPOINT_URL", "AWS_ENDPOINT_URL_S3"} {
		if address := strings.TrimSpace(os.Getenv(name)); address != "" {
			add(Connection{Key: "$" + name, Address: address, TLS: scheme(address) == "https"})
		}
	}
	if address := strings.TrimSpace(os.Getenv("STORAGE_EMULATOR_HOST")); address != "" && c.GCS.Endpoint == "" {
		add(Connection{Key: "$STORAGE_EMULATOR_HOST", Address: address, TLS: scheme(address) == "https"})
	}
	for i, source := range c.Catalog.Sources {
		if source.URL != "" {
			add(Connection{
				Key: "catalog.sources[" + strconv.Itoa(i) + "].url", Address: source.URL,
				TLS: scheme(source.URL) == "https",
			})
		}
	}
	names := make([]string, 0, len(c.Plugins))
	for name := range c.Plugins {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if address := c.Plugins[name].URL; address != "" && scheme(address) != "unix" {
			add(Connection{Key: "plugins." + name + ".url", Address: address, TLS: scheme(address) == "https"})
		}
	}
	if c.Mode == ModeEditorial && c.Editorial.Leader.Lease != "" && !c.LeaseInBucket() { // a bucket: its service
		add(Connection{Key: "editorial.leader", Address: "the API of Kubernetes", TLS: true})
	}
	connectionsMu.Lock()
	lists := slices.Clone(connections)
	connectionsMu.Unlock()
	for _, list := range lists {
		out = append(out, list(c)...)
	}
	return out
}

// scheme is the scheme of an address in lower case; "http" for one without (host:port).
func scheme(address string) string {
	if !strings.Contains(address, "://") && !strings.HasPrefix(address, "unix:") {
		return "http"
	}
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil {
		return ""
	}
	return strings.ToLower(parsed.Scheme)
}
