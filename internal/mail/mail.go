// Package mail sends the e-mails of Camus, such as the invitations of the visitors of a site and the links that set
// their password again (see package visitor). It speaks SMTP itself (SMTP), with STARTTLS or TLS and a name and a
// password; without a server it writes the messages to the log (Log), which is enough for trying it out. A message is
// plain text in UTF-8, which reaches every mail program; it may come as HTML as well (Message.HTML), and then mail
// programs show that and keep the text for those that cannot (multipart/alternative). Files may go with it as
// attachments (Message.Files, multipart/mixed).
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/transport"
)

// Message is an e-mail to one address.
type Message struct {
	To      string // an address, with a name or without ("Ada <ada@example.org>")
	Subject string
	Text    string // the body, plain text
	// HTML is the body as an HTML document as well, "" for none: the mail program shows it, and the text where it
	// cannot.
	HTML string
	// Header holds fields of the header besides those every message has, in this order, such as List-Unsubscribe
	// (name, value; ASCII, one line each).
	Header [][2]string
	// Kind is what the message is, for the metrics (camus.mail.messages): a word of the sender, such as "invitation".
	Kind string
	// Files go with the message as attachments, after its text.
	Files []File
}

// File is an attachment of a message.
type File struct {
	Name string `json:"name"` // as the mail program shows it
	Type string `json:"type"` // its media type, such as application/pdf
	Data []byte `json:"data"`
}

// ErrRefused says that the mail server refused the recipient for good (a 5xx answer to the address); sending to it
// again is of no use, unlike after an error of the connection or a 4xx answer, which may pass.
var ErrRefused = errors.New("the mail server refused the recipient")

// ErrMalformed says that the message cannot be written as a mail (a recipient that is no address, a field of the
// header that would add lines to it); sending it again is of no use either.
var ErrMalformed = errors.New("the message cannot be written as a mail")

// Sender sends messages.
type Sender interface {
	Send(ctx context.Context, msg Message) error
}

// Config is how SMTP reaches the server that takes the messages on.
type Config struct {
	From     string // the sender, with a name or without ("Example <noreply@example.org>")
	Host     string
	Port     int    // default: 587 with starttls, 465 with tls, 25 with none
	Username string // "": no authentication
	Password string
	// TLS: starttls (default: the connection becomes encrypted before anything is said), tls (encrypted from the
	// start, port 465) or none (only for a server on the same machine or in the same pod).
	TLS     string
	Timeout time.Duration // for a whole message, default 30s
	// Log takes what goes wrong in sending, with the answer of the mail server (default: slog.Default()).
	Log *slog.Logger
}

// SMTP sends through a mail server.
type SMTP struct {
	cfg  Config
	from *mail.Address
}

// NewSMTP checks the configuration and fills in the defaults.
func NewSMTP(cfg Config) (*SMTP, error) {
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return nil, fmt.Errorf("mail.from %q is no address: %w", cfg.From, err)
	}
	if cfg.Host == "" {
		return nil, errors.New("mail.smtp.host is missing")
	}
	if cfg.TLS == "" {
		cfg.TLS = "starttls"
	}
	defaultPort := map[string]int{"starttls": 587, "tls": 465, "none": 25}
	if _, ok := defaultPort[cfg.TLS]; !ok {
		return nil, fmt.Errorf("mail.smtp.tls must be starttls, tls or none, got %q", cfg.TLS)
	}
	if cfg.Port == 0 {
		cfg.Port = defaultPort[cfg.TLS]
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &SMTP{cfg: cfg, from: from}, nil
}

// Send delivers the message to the mail server, which sends it on. What fails, it logs, with the answer of the mail
// server (such as "535 Authentication Credentials Invalid" for a wrong password), unless the caller logs it itself
// (CallerLogs): whoever only gets the error back, such as the editorial UI, shows no more than that it failed.
func (s *SMTP) Send(ctx context.Context, msg Message) error {
	err := s.send(ctx, msg)
	count(ctx, msg.Kind, err)
	if err != nil && ctx.Value(callerLogs{}) == nil {
		s.cfg.Log.WarnContext(ctx, "an e-mail could not be sent", "kind", msg.Kind, "to", msg.To, "err", err)
	}
	return err
}

type callerLogs struct{}

// CallerLogs says to the SMTP sender that the caller logs a failure itself, with the error (such as Queue, which adds
// when it tries again), so that it stands in the log once.
func CallerLogs(ctx context.Context) context.Context {
	return context.WithValue(ctx, callerLogs{}, true)
}

func (s *SMTP) send(ctx context.Context, msg Message) error {
	to, data, err := compose(s.from, msg, time.Now())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, s.cfg.Timeout)
	defer cancel()
	address := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("mail server %s: %w", address, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	secure := transport.Client(&tls.Config{ServerName: s.cfg.Host})
	if s.cfg.TLS == "tls" {
		conn = tls.Client(conn, secure)
	}
	client, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("mail server %s: %w", address, err)
	}
	defer client.Close()
	if s.cfg.TLS == "starttls" {
		if err := client.StartTLS(secure); err != nil {
			return fmt.Errorf("mail server %s: STARTTLS: %w", address, err)
		}
	}
	if s.cfg.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)); err != nil {
			return fmt.Errorf("mail server %s: sign-in: %w", address, err)
		}
	}
	if err := client.Mail(s.from.Address); err != nil {
		return fmt.Errorf("mail server %s: sender: %w", address, err)
	}
	if err := client.Rcpt(to.Address); err != nil {
		var reply *textproto.Error
		if errors.As(err, &reply) && reply.Code >= 500 {
			return fmt.Errorf("mail server %s: recipient: %w: %w", address, ErrRefused, err)
		}
		return fmt.Errorf("mail server %s: recipient: %w", address, err)
	}
	body, err := client.Data()
	if err != nil {
		return fmt.Errorf("mail server %s: %w", address, err)
	}
	if _, err := body.Write(data); err != nil {
		return fmt.Errorf("mail server %s: %w", address, err)
	}
	if err := body.Close(); err != nil {
		return fmt.Errorf("mail server %s: the message was not taken: %w", address, err)
	}
	return client.Quit()
}

// compose checks the message and writes it as the mail server gets it: the header, then the text in quoted-printable,
// so that umlauts and long lines arrive as they are; with HTML, the text and the HTML as the two parts of one
// multipart/alternative, the text first (RFC 2046: the plainest first); with files, that and each file in base64 as
// the parts of one multipart/mixed.
func compose(from *mail.Address, msg Message, now time.Time) (*mail.Address, []byte, error) {
	if strings.ContainsAny(msg.To, "\r\n") {
		return nil, nil, fmt.Errorf("mail: %w: a line break in the recipient", ErrMalformed)
	}
	// a subject is a line: one that the title of a page or a task brings with a line break goes as one, and adds
	// no line to the header
	msg.Subject = oneLine(msg.Subject)
	for _, field := range msg.Header {
		if !headerName.MatchString(field[0]) || strings.ContainsAny(field[1], "\r\n") || !ascii(field[1]) {
			return nil, nil, fmt.Errorf("mail: %w: the header field %q", ErrMalformed, field[0])
		}
	}
	to, err := mail.ParseAddress(msg.To)
	if err != nil {
		return nil, nil, fmt.Errorf("mail: %w: %q is no address: %w", ErrMalformed, msg.To, err)
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, nil, err
	}
	_, domain, _ := strings.Cut(from.Address, "@")
	content, body, err := composeBody(msg, "camus-"+hex.EncodeToString(id))
	if err == nil && len(msg.Files) > 0 {
		content, body, err = attach(content, body, msg.Files, "camus-mixed-"+hex.EncodeToString(id))
	}
	if err != nil {
		return nil, nil, err
	}
	var out bytes.Buffer
	for _, field := range append([][2]string{
		{"From", from.String()},
		{"To", to.String()},
		{"Subject", mime.QEncoding.Encode("utf-8", msg.Subject)},
		{"Date", now.Format(time.RFC1123Z)},
		{"Message-ID", "<" + hex.EncodeToString(id) + "@" + domain + ">"},
		{"MIME-Version", "1.0"},
	}, append(content, [2]string{"Auto-Submitted", "auto-generated"})...) { // no out-of-office answers
		out.WriteString(field[0] + ": " + field[1] + "\r\n")
	}
	for _, field := range msg.Header {
		out.WriteString(field[0] + ": " + field[1] + "\r\n")
	}
	out.WriteString("\r\n")
	out.Write(body)
	return to, out.Bytes(), nil
}

// oneLine is text on one line: each line break, with the spaces around it, becomes one space.
func oneLine(text string) string {
	if !strings.ContainsAny(text, "\r\n") {
		return text
	}
	lines := strings.FieldsFunc(text, func(r rune) bool { return r == '\r' || r == '\n' })
	for i, line := range lines {
		lines[i] = strings.TrimSpace(line)
	}
	return strings.Join(slices.DeleteFunc(lines, func(line string) bool { return line == "" }), " ")
}

// composeBody is the text of a message, with the HTML where it has one (in parts with boundary): the fields of the
// header that say what it is, and the content.
func composeBody(msg Message, boundary string) ([][2]string, []byte, error) {
	var out bytes.Buffer
	if msg.HTML == "" {
		if err := writeQuoted(&out, msg.Text); err != nil {
			return nil, nil, err
		}
		return [][2]string{
			{"Content-Type", "text/plain; charset=utf-8"}, {"Content-Transfer-Encoding", "quoted-printable"},
		}, out.Bytes(), nil
	}
	parts := multipart.NewWriter(&out)
	if err := parts.SetBoundary(boundary); err != nil {
		return nil, nil, err
	}
	for _, part := range [][2]string{{"text/plain", msg.Text}, {"text/html", msg.HTML}} {
		body, err := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type": {part[0] + "; charset=utf-8"}, "Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, nil, err
		}
		if err := writeQuoted(body, part[1]); err != nil {
			return nil, nil, err
		}
	}
	if err := parts.Close(); err != nil {
		return nil, nil, err
	}
	return [][2]string{{"Content-Type", `multipart/alternative; boundary="` + boundary + `"`}}, out.Bytes(), nil
}

// attach puts the files after the content of a message (its fields of the header and its body), in parts with
// boundary: each with its name (in UTF-8 after RFC 2231 where it is not ASCII) and its type, in base64.
func attach(content [][2]string, body []byte, files []File, boundary string) ([][2]string, []byte, error) {
	var out bytes.Buffer
	parts := multipart.NewWriter(&out)
	if err := parts.SetBoundary(boundary); err != nil {
		return nil, nil, err
	}
	first := textproto.MIMEHeader{}
	for _, field := range content {
		first.Set(field[0], field[1])
	}
	part, err := parts.CreatePart(first)
	if err == nil {
		_, err = part.Write(body)
	}
	if err != nil {
		return nil, nil, err
	}
	for _, file := range files {
		name := strings.Map(func(r rune) rune {
			if r < 0x20 || r == 0x7f || r == '"' || r == '\\' || r == '/' {
				return '_'
			}
			return r
		}, file.Name)
		kind := mime.FormatMediaType(file.Type, map[string]string{"name": name})
		if kind == "" {
			kind = mime.FormatMediaType("application/octet-stream", map[string]string{"name": name})
		}
		part, err := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {kind},
			"Content-Disposition":       {mime.FormatMediaType("attachment", map[string]string{"filename": name})},
			"Content-Transfer-Encoding": {"base64"},
		})
		if err != nil {
			return nil, nil, err
		}
		encoded := base64.StdEncoding.EncodeToString(file.Data)
		for len(encoded) > 76 { // the lines of e-mails are short (RFC 2045)
			_, _ = io.WriteString(part, encoded[:76]+"\r\n")
			encoded = encoded[76:]
		}
		if _, err := io.WriteString(part, encoded+"\r\n"); err != nil {
			return nil, nil, err
		}
	}
	if err := parts.Close(); err != nil {
		return nil, nil, err
	}
	return [][2]string{{"Content-Type", `multipart/mixed; boundary="` + boundary + `"`}}, out.Bytes(), nil
}

// writeQuoted writes a text in quoted-printable, with the line ends of e-mails (CRLF).
func writeQuoted(w io.Writer, body string) error {
	text := quotedprintable.NewWriter(w)
	lines := strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n")
	if _, err := text.Write([]byte(lines)); err != nil {
		return err
	}
	return text.Close()
}

// headerName is the name of a field of the header (RFC 5322: printable ASCII without the colon).
var headerName = regexp.MustCompile(`^[A-Za-z0-9-]{1,76}$`)

func ascii(text string) bool {
	for _, r := range text {
		if r < 0x20 || r > 0x7e {
			return false
		}
	}
	return true
}

// Log writes the messages to the log instead of sending them: for trying Camus out without a mail server. Whoever
// reads the log reads the links in them, so a server for real use sends through SMTP.
type Log struct {
	Log *slog.Logger
}

// Send writes the message to the log.
func (l Log) Send(ctx context.Context, msg Message) error {
	countAs(ctx, msg.Kind, resultLogged)
	l.Log.WarnContext(ctx, "e-mail not sent (mail.smtp is not configured), here is what it says",
		"to", msg.To, "subject", msg.Subject, "text", msg.Text, "html", len(msg.HTML) > 0, "files", len(msg.Files))
	return nil
}

// Outbox keeps the messages instead of sending them (the tests).
type Outbox struct {
	mu   sync.Mutex
	sent []Message
	fail error // what Send returns instead of keeping a message; nil: none
}

// Send keeps the message, or fails as Fail says.
func (o *Outbox) Send(_ context.Context, msg Message) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail != nil {
		return o.fail
	}
	o.sent = append(o.sent, msg)
	return nil
}

// Fail makes Send return err from now on, as a mail server out of reach; nil ends that.
func (o *Outbox) Fail(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.fail = err
}

// Sent are the messages kept so far.
func (o *Outbox) Sent() []Message {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]Message{}, o.sent...)
}
