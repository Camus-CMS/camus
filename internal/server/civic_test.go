package server_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The demo site of a town runs on the extension Civic services and its theme Agora: the home page opens with the
// finder, the popular services and the life events; the register lists the services from A to Z under their titles and
// their other names, umlauts under their letters; a service says what to bring, what it costs and where to go, with
// the forms to download; an office lists its contact persons and its services, which point to it; a life event its
// services; the statement on accessibility and the easy language stand as public bodies must publish them.
func TestCivicRegisterServicesOfficesAndAccessibility(t *testing.T) {
	env, _ := shippedSites(t, "lindenhain")
	publish(t, env.handler("editorial"), "Lindenhain")
	live := env.handler("live")
	site := host("lindenhain.localtest.me")
	get := func(path string) string {
		t.Helper()
		w := do(live, "GET", path, site)
		if w.Code != 200 {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	contains := func(what, page string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(page, want) {
				t.Errorf("%s lacks %q", what, want)
			}
		}
	}
	eventually(t, "live serves the site", func() bool {
		return strings.Contains(do(live, "GET", "/", site).Body.String(), "Stadt Lindenhain")
	})

	contains("the home page", get("/"),
		"/assets/css/agora.css", `<a class="skip" href="#main">Zum Inhalt springen</a>`, `<main id="main" tabindex="-1">`,
		`href="/leichte-sprache"`, `href="/gebaerdensprache"`,
		`<a class="card-link" href="/leistungen/personalausweis">`, `<a class="card-link" href="/lebenslagen/umzug">`)

	// the register: the letters without a service are not linked; Ö under O and Ü under U, before Ummeldung
	register := get("/leistungen")
	contains("the register", register,
		`data-register data-singular="Ein Eintrag" data-plural="{n} Einträge"`,
		`<li><a href="#a" data-letter="a">A</a></li>`, `<li><span aria-hidden="true">C</span></li>`,
		`<section class="letter" id="o" aria-labelledby="letter-o" data-letter-section>`,
		`<span class="register-alias">Öffentliche Veranstaltung</span> <span class="register-see">siehe</span> <a href="/leistungen/veranstaltung">`,
		`<span class="register-alias">Perso</span> <span class="register-see">siehe</span> <a href="/leistungen/personalausweis">`)
	if u, um := strings.Index(register, "Überführungskennzeichen"), strings.Index(register, ">Ummeldung<"); u < 0 || um < 0 || u > um {
		t.Errorf("Überführungskennzeichen is not under U before Ummeldung: %d, %d", u, um)
	}

	// a service: what to bring as a list to tick, the forms with their kind and size, the office and the life events
	service := get("/leistungen/wohnsitz-anmelden")
	contains("the service", service,
		`<p class="kicker">Leistung</p>`, `id="documents"`, `id="fees"`, `id="forms"`,
		`href="/media/formulare/anmeldung-wohnsitz.pdf?v=`, `download>anmeldung-wohnsitz.pdf</a> <span class="file-info">(PDF, 900 B)</span>`,
		`href="/dienststellen/buergerbuero"`, `href="/lebenslagen/umzug"`,
		"Bundesmeldegesetz")

	// an office: its contact persons point to it (field office), and so do its services (field offices)
	office := get("/dienststellen/buergerbuero")
	contains("the office", office,
		"01234 5678-100", `href="/ansprechpersonen/anna-schulz"`, `href="/ansprechpersonen/mehmet-kaya"`,
		`href="/leistungen/personalausweis"`, `href="/leistungen/wohnsitz-anmelden"`)
	if strings.Contains(office, `href="/ansprechpersonen/sabine-wolff"`) || strings.Contains(office, `href="/leistungen/eheschliessung"`) {
		t.Errorf("the office lists what belongs to the registry office: %s", textOf(do(live, "GET", "/dienststellen/buergerbuero", site)))
	}
	if move := get("/lebenslagen/umzug"); !strings.Contains(move, `href="/leistungen/wohnsitz-anmelden"`) || strings.Contains(move, `href="/leistungen/bauantrag"`) {
		t.Errorf("the life event's services: %s", textOf(do(live, "GET", "/lebenslagen/umzug", site)))
	}

	contains("the statement on accessibility", get("/barrierefreiheit"), "EN 301 549", "teilweise")
	contains("the easy language", get("/leichte-sprache"), `href="/leichte-sprache/buergerbuero"`)
	for _, path := range []string{
		"/dienststellen", "/lebenslagen", "/aktuelles", "/ansprechpersonen/anna-schulz", "/leichte-sprache/buergerbuero",
		"/gebaerdensprache", "/suche?q=Ausweis", "/media/wappen.svg", "/media/formulare/hundesteuer.pdf", "/assets/js/agora.js",
	} {
		if w := do(live, "GET", path, site); w.Code != 200 {
			t.Errorf("GET %s: %d", path, w.Code)
		}
	}
}

// The extension brings plain views of its types and elements, so a site can use it with any theme: here the demo site
// with the built-in one.
func TestCivicExtensionWorksInAnyTheme(t *testing.T) {
	env, sites := shippedSites(t, "demo")
	for name, yaml := range map[string]string{
		"demo/_site.yaml":               "type: site\ntitle: demo\nfields:\n  extensions: [club, demo, civic]\n",
		"demo/amt/index.yaml":           "type: service-index\ntitle: Services\nfields:\n  source: /amt\n",
		"demo/amt/passport.yaml":        "type: service\ntitle: Passport\nfields:\n  aliases: [Travel document]\n  offices: [ref:/stellen/front]\n  documents: \"A photo\\nThe old passport\"\n  fees: 70 Euro\n",
		"demo/amt/zoning.yaml":          "type: service\ntitle: Zoning\nfields:\n  offices: [ref:/stellen/building]\n",
		"demo/stellen/front.yaml":       "type: office\ntitle: Front office\nfields:\n  address: \"Market 1\\n12345 Town\"\n  phone: \"01234 5678-100\"\n  access: step-free\n",
		"demo/stellen/building.yaml":    "type: office\ntitle: Building office\n",
		"demo/stellen/leute/ada.yaml":   "type: contact\ntitle: Ada Example\nfields:\n  role: Clerk\n  office: [ref:/stellen/front]\n",
		"demo/stellen/leute/brian.yaml": "type: contact\ntitle: Brian Example\nfields:\n  office: [ref:/stellen/building]\n",
	} {
		path := filepath.Join(sites, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	publish(t, env.handler("editorial"), "Civic services in the built-in theme")
	live := env.handler("live")
	demo := host("demo.localtest.me")
	eventually(t, "live", func() bool { return do(live, "GET", "/amt", demo).Code == 200 })

	register := do(live, "GET", "/amt", demo).Body.String()
	for _, want := range []string{`<a href="/amt/passport"><strong>Passport</strong></a>`, `Travel document: see <a href="/amt/passport">Passport</a>`, `<h2>Z</h2>`} {
		if !strings.Contains(register, want) {
			t.Errorf("the register in the built-in theme lacks %q", want)
		}
	}
	page := do(live, "GET", "/amt/passport", demo).Body.String()
	for _, want := range []string{"A photo", "The old passport", "70 Euro", `href="/stellen/front"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the service in the built-in theme lacks %q", want)
		}
	}
	office := do(live, "GET", "/stellen/front", demo).Body.String()
	for _, want := range []string{"Step-free access", `href="/stellen/leute/ada"`, `href="/amt/passport"`} {
		if !strings.Contains(office, want) {
			t.Errorf("the office in the built-in theme lacks %q", want)
		}
	}
	if strings.Contains(office, `href="/stellen/leute/brian"`) || strings.Contains(office, `href="/amt/zoning"`) {
		t.Errorf("the office lists what belongs to another: %s", textOf(do(live, "GET", "/stellen/front", demo)))
	}
}
