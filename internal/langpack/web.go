package langpack

import (
	"encoding/json"
	"net/http"
)

// Cookie keeps the language a browser chose for the pages of the editorial server (its UI and its sign-in pages), for
// every path under /_camus/: their scripts set it, the server reads it for the texts it sends them (see Script) and for
// the e-mails a sign-in sends.
const Cookie = "camus_lang"

// Chosen is the language the browser of r chose for the pages of the editorial server, where the set has it, else
// English.
func (s *Set) Chosen(r *http.Request) string {
	if cookie, err := r.Cookie(Cookie); err == nil && s.Pack(cookie.Value) != nil {
		return cookie.Value
	}
	return "en"
}

// Script gives a page of the editorial server its texts in lang: it sets window.CamusLanguage to the language, its
// direction (see Direction), the languages to choose from (code → name in itself) and the translations of the part
// (see Catalog). The page loads it before its other scripts.
func (s *Set) Script(lang string, part Part) []byte {
	s.mu.Lock()
	script, ok := s.scripts[lang+" "+string(part)]
	s.mu.Unlock()
	if ok {
		return script
	}
	languages := map[string]string{}
	for _, language := range s.Languages() {
		languages[language.Code] = language.Name
	}
	order := make([]string, 0, len(s.codes))
	order = append(order, s.codes...)
	data, err := json.Marshal(map[string]any{
		"lang": lang, "dir": Direction(lang), "languages": languages, "order": order, "texts": s.Catalog(lang, part),
	})
	if err != nil { // texts are strings: it cannot fail
		data = []byte(`{"lang":"en","dir":"ltr","languages":{"en":"English"},"order":["en"],"texts":{}}`)
	}
	script = append(append([]byte("window.CamusLanguage = "), data...), ";\n"...)
	s.mu.Lock()
	s.scripts[lang+" "+string(part)] = script
	s.mu.Unlock()
	return script
}
