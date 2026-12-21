package theme

import (
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Template functions for content elements of the core: the video of a video service (element "embed"), questions with
// their answers (element "faq"), a place on a map (element "map") and the aspect ratio of a frame.

// VideoEmbed is a video of YouTube or Vimeo as the element "embed" shows it.
type VideoEmbed struct {
	Service string // "YouTube" or "Vimeo"
	Src     string // the address of its player, which plays it at once: for the frame the visitor asks for
	Link    string // the address of its page on the service
}

var (
	youTubeID   = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	vimeoID     = regexp.MustCompile(`^[0-9]{1,12}$`)
	vimeoHash   = regexp.MustCompile(`^[0-9a-f]{6,20}$`)
	timeParts   = regexp.MustCompile(`^(?:([0-9]+)h)?(?:([0-9]+)m)?(?:([0-9]+)s?)?$`)
	ratioDigits = regexp.MustCompile(`^([0-9]{1,4}):([0-9]{1,4})$`)
)

// videoEmbed ADDRESS: the video at an address of YouTube or Vimeo as the browser shows it (its page, a short link, a
// player, a short), nil for any other address. YouTube plays it from youtube-nocookie.com and Vimeo with dnt=1: neither
// sets cookies for it. A start time of the address (t=90, t=1m30s, start=90, Vimeo's #t=90s) is kept.
func videoEmbed(value any) *VideoEmbed {
	text, _ := value.(string)
	address, err := url.Parse(strings.TrimSpace(text))
	if err != nil || (address.Scheme != "https" && address.Scheme != "http") {
		return nil
	}
	host := strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(address.Hostname()), "www."), "m.")
	parts := strings.Split(strings.Trim(address.Path, "/"), "/")
	switch host {
	case "youtube.com", "youtube-nocookie.com", "youtu.be":
		return youTube(host, parts, address.Query())
	case "vimeo.com", "player.vimeo.com":
		return vimeo(parts, address)
	}
	return nil
}

// VideoLink is the address of the video at an address of YouTube or Vimeo (its page, a short link, its player) as its
// page on the service; "" for any other address. The import of WordPress takes the player of an embedded video so.
func VideoLink(address string) string {
	if embed := videoEmbed(address); embed != nil {
		return embed.Link
	}
	return ""
}

func youTube(host string, parts []string, query url.Values) *VideoEmbed {
	var id string
	switch {
	case host == "youtu.be" && len(parts) == 1:
		id = parts[0]
	case len(parts) == 1 && parts[0] == "watch":
		id = query.Get("v")
	case len(parts) == 2 && (parts[0] == "embed" || parts[0] == "shorts" || parts[0] == "live" || parts[0] == "v"):
		id = parts[1]
	}
	if !youTubeID.MatchString(id) {
		return nil
	}
	params := url.Values{"autoplay": {"1"}, "rel": {"0"}} // rel=0: after it, videos of the same channel only
	link := "https://www.youtube.com/watch?v=" + id
	if start := seconds(query.Get("t"), query.Get("start")); start > 0 {
		params.Set("start", strconv.Itoa(start))
		link += "&t=" + strconv.Itoa(start) + "s"
	}
	return &VideoEmbed{
		Service: "YouTube",
		Src:     "https://www.youtube-nocookie.com/embed/" + id + "?" + params.Encode(),
		Link:    link,
	}
}

// vimeo: vimeo.com/ID, vimeo.com/ID/HASH (a video not listed), vimeo.com/channels/NAME/ID and the like,
// player.vimeo.com/video/ID?h=HASH.
func vimeo(parts []string, address *url.URL) *VideoEmbed {
	id, hash := "", address.Query().Get("h")
	for i, part := range parts {
		if vimeoID.MatchString(part) {
			id = part
			if i+1 < len(parts) && hash == "" {
				hash = parts[i+1]
			}
			break
		}
	}
	if id == "" {
		return nil
	}
	params := url.Values{"autoplay": {"1"}, "dnt": {"1"}}
	link := "https://vimeo.com/" + id
	if vimeoHash.MatchString(hash) {
		params.Set("h", hash)
		link += "/" + hash
	}
	src := "https://player.vimeo.com/video/" + id + "?" + params.Encode()
	if start := seconds(strings.TrimPrefix(address.Fragment, "t=")); start > 0 {
		src += "#t=" + strconv.Itoa(start) + "s"
		link += "#t=" + strconv.Itoa(start) + "s"
	}
	return &VideoEmbed{Service: "Vimeo", Src: src, Link: link}
}

// seconds: the first of the times that can be read, as seconds ("90", "90s", "1m30s", "1h2m"); 0 for none.
func seconds(times ...string) int {
	for _, text := range times {
		match := timeParts.FindStringSubmatch(text)
		if text == "" || match == nil {
			continue
		}
		total := 0
		for i, unit := range []int{3600, 60, 1} {
			n, _ := strconv.Atoi(match[i+1])
			total += n * unit
		}
		return total
	}
	return 0
}

// MapEmbed is a place on a map of OpenStreetMap as the element "map" shows it.
type MapEmbed struct {
	Src  string // the address of the map with a marker on the place, for the frame the visitor asks for
	Link string // the address of the place on openstreetmap.org, for a link that needs no script
}

// mapEmbed LATITUDE LONGITUDE ZOOM: the place at the coordinates on a map of OpenStreetMap, the zoom between 5 (a
// country) and 19 (a building), 16 for none; nil where the coordinates are none or not on the map. The map of the
// frame shows an area around the place about as wide as a page at that zoom, with a marker on it.
func mapEmbed(latitude, longitude, zoom any) *MapEmbed {
	lat, latOK := coordinate(latitude)
	lon, lonOK := coordinate(longitude)
	if !latOK || !lonOK || lat < -85 || lat > 85 || lon < -180 || lon > 180 {
		return nil
	}
	level, ok := coordinate(zoom)
	if !ok {
		level = 16
	}
	level = math.Round(min(max(level, 5), 19))
	// Degrees of longitude a pixel spans at the zoom, on tiles of 256 pixels; the frame is about 800 by 450 of them,
	// and a degree of latitude is longer by the cosine of it (Mercator).
	perPixel := 360 / (256 * math.Pow(2, level))
	halfWidth, halfHeight := 400*perPixel, 225*perPixel*math.Cos(lat*math.Pi/180)
	number := func(value float64) string { return strconv.FormatFloat(value, 'f', 6, 64) }
	query := url.Values{}
	query.Set("bbox", strings.Join([]string{number(max(lon-halfWidth, -180)), number(max(lat-halfHeight, -85)),
		number(min(lon+halfWidth, 180)), number(min(lat+halfHeight, 85))}, ","))
	query.Set("layer", "mapnik")
	query.Set("marker", number(lat)+","+number(lon))
	place := strconv.Itoa(int(level)) + "/" + number(lat) + "/" + number(lon)
	return &MapEmbed{
		Src:  "https://www.openstreetmap.org/export/embed.html?" + query.Encode(),
		Link: "https://www.openstreetmap.org/?mlat=" + number(lat) + "&mlon=" + number(lon) + "#map=" + place,
	}
}

// coordinate is a number of a field as YAML holds it (an integer, a float or a text with a point or a comma).
func coordinate(value any) (float64, bool) {
	text := strings.Replace(strings.TrimSpace(fmt.Sprint(value)), ",", ".", 1)
	if value == nil || text == "" {
		return 0, false
	}
	number, err := strconv.ParseFloat(text, 64)
	return number, err == nil && !math.IsNaN(number) && !math.IsInf(number, 0)
}

// aspect RATIO: an aspect ratio of the fields of type ratio ("16:9") as CSS writes it ("16 / 9"), for aspect-ratio;
// "auto" for anything else.
func aspect(value any) template.CSS {
	text, _ := value.(string)
	match := ratioDigits.FindStringSubmatch(text)
	if match == nil || match[1] == "0" || match[2] == "0" {
		return "auto"
	}
	return template.CSS(match[1] + " / " + match[2]) //nolint:gosec // G203: digits only, see ratioDigits
}

// FAQEntry is a question of the element "faq" with its answer.
type FAQEntry struct {
	Question Block   // the heading, with its anchor and its style (see attrs)
	Answer   []Block // the blocks below it up to the next heading, for the partial "prose" (see blocks)
}

// FAQ is what the element "faq" shows: its questions, and the blocks before the first of them.
type FAQ struct {
	Intro   []Block
	Entries []FAQEntry
}

// faq TEXT reads running text (see blocks) as questions and their answers: every heading ("## ", "### ") is a
// question, the blocks below it up to the next heading its answer.
func faq(value any) FAQ {
	var out FAQ
	for _, block := range blocks(value) {
		switch {
		case block.Kind == "h2" || block.Kind == "h3":
			out.Entries = append(out.Entries, FAQEntry{Question: block})
		case len(out.Entries) == 0:
			out.Intro = append(out.Intro, block)
		default:
			last := &out.Entries[len(out.Entries)-1]
			last.Answer = append(last.Answer, block)
		}
	}
	return out
}

// faqLD TEXT: the questions and answers of running text (see faq) as data for search engines, a schema.org FAQPage in
// JSON-LD for <script type="application/ld+json">, the answers as plain text; "" when no question has an answer.
func faqLD(value any) template.JS {
	var questions []map[string]any
	for _, entry := range faq(value).Entries {
		answer := plainBlocks(entry.Answer)
		if strings.TrimSpace(answer) == "" {
			continue
		}
		questions = append(questions, map[string]any{
			"@type":          "Question",
			"name":           plainBlocks([]Block{entry.Question}),
			"acceptedAnswer": map[string]any{"@type": "Answer", "text": answer},
		})
	}
	if questions == nil {
		return ""
	}
	out, err := json.Marshal(map[string]any{
		"@context": "https://schema.org", "@type": "FAQPage", "mainEntity": questions,
	})
	if err != nil {
		return ""
	}
	// json.Marshal writes <, > and & as < and the like: the text cannot end the script
	return template.JS(out) //nolint:gosec // G203: JSON of plain text, see above
}
