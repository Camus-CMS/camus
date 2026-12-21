package mail

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeServer takes one message over SMTP, as a mail server on the same machine would, and hands on what it got; it
// answers RCPT with rcpt ("250 ok" when empty).
func fakeServer(t *testing.T, rcpt string) (port int, got <-chan string) {
	t.Helper()
	return answeringServer(t, map[string]string{"RCPT": rcpt})
}

// answeringServer is fakeServer with the answers to the verbs in answers ("250 ok" for the others); it offers AUTH.
func answeringServer(t *testing.T, answers map[string]string) (port int, got <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	messages := make(chan string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		in := bufio.NewReader(conn)
		say := func(line string) { _, _ = io.WriteString(conn, line+"\r\n") }
		say("220 localhost ESMTP")
		var dialog strings.Builder
		for {
			line, err := in.ReadString('\n')
			if err != nil {
				return
			}
			dialog.WriteString(line)
			switch verb := strings.ToUpper(strings.Fields(line + " x")[0]); verb {
			case "EHLO", "HELO":
				say("250-localhost")
				say("250-AUTH PLAIN")
				say("250 8BITMIME")
			case "DATA":
				say("354 go ahead")
				for {
					data, err := in.ReadString('\n')
					if err != nil || data == ".\r\n" {
						break
					}
					dialog.WriteString(data)
				}
				say("250 queued")
			case "QUIT":
				say("221 bye")
				messages <- dialog.String()
				return
			default:
				if answer := answers[verb]; answer != "" {
					say(answer)
				} else {
					say("250 ok")
				}
			}
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, messages
}

// A message reaches the mail server with its header and its text, umlauts and all.
func TestSMTPDeliversAMessage(t *testing.T) {
	port, got := fakeServer(t, "")
	sender, err := NewSMTP(Config{From: "Club <noreply@example.org>", Host: "127.0.0.1", Port: port, TLS: "none"})
	if err != nil {
		t.Fatal(err)
	}
	err = sender.Send(context.Background(), Message{
		To: "ada@example.org", Subject: "Welcome to the club", Text: "Hello Jürgen!\nThe link: https://example.org/x",
		Header: [][2]string{{"List-Unsubscribe", "<https://example.org/off?token=abc>"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var dialog string
	select {
	case dialog = <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("the server got nothing")
	}
	for _, want := range []string{
		"MAIL FROM:<noreply@example.org>", "RCPT TO:<ada@example.org>", "Subject: Welcome to the club",
		`From: "Club" <noreply@example.org>`, "Content-Type: text/plain; charset=utf-8", "Auto-Submitted: auto-generated",
		"List-Unsubscribe: <https://example.org/off?token=abc>\r\n",
	} {
		if !strings.Contains(dialog, want) {
			t.Errorf("the server got no %q:\n%s", want, dialog)
		}
	}
	_, body, _ := strings.Cut(dialog, "\r\n\r\n")
	text, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(body)))
	if err != nil || !strings.Contains(string(text), "Hello Jürgen!\r\nThe link: https://example.org/x") {
		t.Errorf("the text: %q %v", text, err)
	}
}

// A recipient the mail server refuses for good is ErrRefused; one it refuses for now is not.
func TestARefusedRecipientIsTold(t *testing.T) {
	for answer, refused := range map[string]bool{
		"550 5.1.1 no such mailbox": true, "450 4.2.0 mailbox busy, try later": false,
	} {
		port, _ := fakeServer(t, answer)
		sender, err := NewSMTP(Config{From: "noreply@example.org", Host: "127.0.0.1", Port: port, TLS: "none"})
		if err != nil {
			t.Fatal(err)
		}
		err = sender.Send(context.Background(), Message{To: "ada@example.org", Subject: "Hello", Text: "Hello"})
		if err == nil || errors.Is(err, ErrRefused) != refused {
			t.Errorf("%s: %v", answer, err)
		}
	}
}

// A message that cannot be sent leaves a line in the log with the answer of the mail server, such as a refused sign-in,
// and never the password or the text; a caller that logs it itself (CallerLogs) gets no second line.
func TestAFailureIsLoggedWithTheAnswerOfTheServer(t *testing.T) {
	for _, quiet := range []bool{false, true} {
		port, _ := answeringServer(t, map[string]string{"AUTH": "535 Authentication Credentials Invalid"})
		var logs strings.Builder
		sender, err := NewSMTP(Config{
			From: "noreply@example.org", Host: "127.0.0.1", Port: port, TLS: "none", Username: "camus",
			Password: "hunter2", Log: slog.New(slog.NewTextHandler(&logs, nil)),
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		if quiet {
			ctx = CallerLogs(ctx)
		}
		err = sender.Send(ctx, Message{To: "ada@example.org", Subject: "Hello", Text: "the secret link", Kind: "test"})
		if err == nil || !strings.Contains(err.Error(), "sign-in: 535") {
			t.Fatalf("the error: %v", err)
		}
		line := logs.String()
		if quiet {
			if line != "" {
				t.Errorf("CallerLogs, and still: %s", line)
			}
			continue
		}
		for _, want := range []string{"level=WARN", "kind=test", "to=ada@example.org", "sign-in: 535", "Authentication Credentials Invalid"} {
			if !strings.Contains(line, want) {
				t.Errorf("no %q in the log: %s", want, line)
			}
		}
		for _, never := range []string{"hunter2", "secret link"} {
			if strings.Contains(line, never) {
				t.Errorf("%q in the log: %s", never, line)
			}
		}
	}
}

// A line break in the recipient or a field of the header would add lines to the header; such a message is refused,
// as one that cannot be written as a mail at all (ErrMalformed). One in the subject goes as a space.
func TestALineBreakInTheHeaderIsRefused(t *testing.T) {
	from := "noreply@example.org"
	sender, err := NewSMTP(Config{From: from, Host: "127.0.0.1", Port: 1, TLS: "none"})
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range []Message{
		{To: "ada@example.org\nBcc: all@example.org", Subject: "Hello"},
		{To: "no recipient", Subject: "Hello"},
		{To: "ada@example.org", Subject: "Hello", Header: [][2]string{{"List-Id", "a\r\nBcc: all@example.org"}}},
		{To: "ada@example.org", Subject: "Hello", Header: [][2]string{{"Bcc: all@example.org\r\nX", "1"}}},
		{To: "ada@example.org", Subject: "Hello", Header: [][2]string{{"List-Id", "Jürgen"}}},
	} {
		if err := sender.Send(context.Background(), msg); !errors.Is(err, ErrMalformed) ||
			strings.Contains(err.Error(), "mail server") {
			t.Errorf("%q / %q was not refused before it was sent: %v", msg.To, msg.Subject, err)
		}
	}
	port, got := fakeServer(t, "")
	if sender, err = NewSMTP(Config{From: from, Host: "127.0.0.1", Port: port, TLS: "none"}); err != nil {
		t.Fatal(err)
	}
	if err := sender.Send(context.Background(), Message{
		To: "ada@example.org", Subject: "Hello \r\n\r\nBcc: all@example.org", Text: "Hello",
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case dialog := <-got:
		if !strings.Contains(dialog, "\r\nSubject: Hello Bcc: all@example.org\r\n") || strings.Contains(dialog, "\r\nBcc:") {
			t.Errorf("a subject with line breaks:\n%s", dialog)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server got nothing")
	}
	if _, err := NewSMTP(Config{From: from, Host: "mail.example.org", TLS: "ssl"}); err == nil {
		t.Error("an unknown kind of TLS")
	}
}

// A message with HTML is the text and the HTML as the two parts of one multipart/alternative, the text first, both in
// quoted-printable; the fields of the header stay as they were.
func TestAMessageWithHTMLHasBothParts(t *testing.T) {
	from, err := mail.ParseAddress("Club <noreply@example.org>")
	if err != nil {
		t.Fatal(err)
	}
	_, data, err := compose(from, Message{
		To: "ada@example.org", Subject: "New", Text: "Hello Jürgen!\nhttps://example.org/x",
		HTML:   `<!doctype html><p style="color:#333">Hello Jürgen! <a href="https://example.org/x">Here</a></p>`,
		Header: [][2]string{{"List-Unsubscribe", "<https://example.org/off>"}},
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := mail.ReadMessage(strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Header.Get("List-Unsubscribe") != "<https://example.org/off>" || parsed.Header.Get("Auto-Submitted") == "" {
		t.Errorf("the header: %v", parsed.Header)
	}
	mediaType, params, err := mime.ParseMediaType(parsed.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/alternative" {
		t.Fatalf("the content type: %q %v", parsed.Header.Get("Content-Type"), err)
	}
	reader := multipart.NewReader(parsed.Body, params["boundary"])
	var got []string
	for {
		part, err := reader.NextPart() // decodes the quoted-printable
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(part)
		got = append(got, part.Header.Get("Content-Type")+" | "+string(body))
	}
	want := []string{
		"text/plain; charset=utf-8 | Hello Jürgen!\r\nhttps://example.org/x",
		`text/html; charset=utf-8 | <!doctype html><p style="color:#333">Hello Jürgen! <a href="https://example.org/x">Here</a></p>`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the parts:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Files go after the text as attachments, each with its name, also one that is not ASCII, and its content as it was.
func TestAMessageCarriesItsFiles(t *testing.T) {
	from, err := mail.ParseAddress("Club <noreply@example.org>")
	if err != nil {
		t.Fatal(err)
	}
	photo := bytes.Repeat([]byte{0xff, 0xd8, 0xff, 0x00, 0x42}, 100) // longer than a line of base64
	_, data, err := compose(from, Message{
		To: "ada@example.org", Subject: "An application", Text: "Here it is.", HTML: "<p>Here it is.</p>",
		Files: []File{
			{Name: "Résumé.pdf", Type: "application/pdf", Data: []byte("%PDF-1.7")},
			{Name: `photo "1".jpg`, Type: "image/jpeg", Data: photo},
		},
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(string(data), "\r\n") {
		if len(line) > 998 {
			t.Fatalf("a line longer than e-mails allow: %d", len(line))
		}
	}
	parsed, err := mail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	mediaType, params, err := mime.ParseMediaType(parsed.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/mixed" {
		t.Fatalf("the content type: %q %v", parsed.Header.Get("Content-Type"), err)
	}
	reader := multipart.NewReader(parsed.Body, params["boundary"])
	var got []string
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(part)
		if part.Header.Get("Content-Transfer-Encoding") == "base64" {
			body, err = base64.StdEncoding.DecodeString(strings.ReplaceAll(string(body), "\r\n", ""))
			if err != nil {
				t.Fatal(err)
			}
		}
		kind, _, _ := mime.ParseMediaType(part.Header.Get("Content-Type"))
		got = append(got, kind+" | "+part.FileName()+" | "+strconv.Itoa(len(body)))
		if part.FileName() == `photo _1_.jpg` && !bytes.Equal(body, photo) {
			t.Error("the photo arrives as it was")
		}
	}
	if len(got) != 3 || !strings.HasPrefix(got[0], "multipart/alternative |  | ") ||
		got[1] != "application/pdf | Résumé.pdf | 8" || got[2] != "image/jpeg | photo _1_.jpg | 500" {
		t.Fatalf("the text and the HTML, then the files: %q", got)
	}
}
