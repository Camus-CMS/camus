package auth

import (
	"net/mail"
	"net/url"
	"strings"

	camusmail "github.com/camus-cms/camus/internal/mail"

	"github.com/camus-cms/camus/internal/langpack"
)

// resetMessage is the e-mail with the link for a new password to the account, in lang (English for any other), with
// the link to the sign-in page at base (editorial.url).
func resetMessage(packs *langpack.Set, lang string, user *User, base, token string) camusmail.Message {
	host := base
	if parsed, err := url.Parse(base); err == nil && parsed.Host != "" {
		host = parsed.Host
	}
	name := user.DisplayName
	if name == "" {
		name = user.Username
	}
	fill := strings.NewReplacer("{name}", name, "{user}", user.Username, "{host}", host,
		"{link}", base+LoginPath+"?reset="+url.QueryEscape(token))
	return camusmail.Message{
		To:      (&mail.Address{Name: user.DisplayName, Address: user.Email}).String(),
		Subject: fill.Replace(packs.String(lang, langpack.Editors, "password.subj")),
		Text:    fill.Replace(packs.String(lang, langpack.Editors, "password.text")),
		Kind:    "password", // as the links of the visitors (camus.mail.kind)
	}
}
