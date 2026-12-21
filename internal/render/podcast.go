package render

import (
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
)

// A podcast is a feed whose entries carry audio: an entry with a field "audio" is an episode, and podcast apps (Apple
// Podcasts, Spotify, Overcast, AntennaPod …) take the file from its <enclosure> and what they show of the episode and
// of the show from the tags of Apple's namespace (itunes:…), which all of them read, and its chapters from Podlove
// Simple Chapters (psc:…). What an entry and its overview say goes by the names of their fields:
//
//	an entry (an episode)  audio         the file: a file of the site or of the library (ref:/…, lib:/…), or the
//	                                     address of one elsewhere (https://…)
//	                       duration      how long it plays: "42:17", "1:02:03", or a number of seconds
//	                       episode       its number, season the number of its season
//	                       episode_type  full, trailer or bonus
//	                       explicit      true for content not meant for children
//	                       image         its own cover, square
//	                       chapters      one a line, when it starts and its title: "12:34 The interview"
//	the overview (the show) image        the cover of the show, square, at least 1400 pixels
//	                       author        who makes it (the name of the site without one)
//	                       email         the address of the owner, to which directories send their questions
//	                       category      a category of Apple Podcasts ("Society & Culture"), subcategory one of it
//	                       explicit      true for content not meant for children (false without it)
//	                       show_type     episodic (the newest first) or serial (in order)
//	                       copyright     whose rights
//
// The extension that brings the types names its fields so; the feed needs no other definition.

// feedPodcast is what the feed of a podcast says of the show.
type feedPodcast struct {
	Author, Email, Image, Category, Subcategory, Explicit, Kind, Copyright string
}

// feedEpisode is what the feed of a podcast says of an episode besides its title, its text and its address.
type feedEpisode struct {
	Audio, AudioType string
	AudioLength      int64
	Duration         string // in seconds
	Number, Season   string
	Kind, Explicit   string
	Image            string
	Chapters         []Chapter
}

// coverWidth is the width asked for of a cover: Apple wants 1400 to 3000 pixels; the largest width of the image
// variants at most, or the original where it is narrower.
const coverWidth = 3000

// podcast reads what the feed says of the show from the fields of its overview.
func (e *Env) podcast(overview *model.Model) *feedPodcast {
	fields := overview.Fields
	show := &feedPodcast{
		Author:      optText(fields, "author", ""),
		Email:       optText(fields, "email", ""),
		Image:       e.coverImage(fields["image"]),
		Category:    optText(fields, "category", ""),
		Subcategory: optText(fields, "subcategory", ""),
		Explicit:    strconv.FormatBool(fields["explicit"] == true),
		Copyright:   optText(fields, "copyright", ""),
	}
	if show.Author == "" {
		show.Author = optString(e.Settings, "site_title", e.Site.Title)
	}
	if show.Category == "" {
		show.Subcategory = ""
	}
	if kind := optText(fields, "show_type", ""); kind == "episodic" || kind == "serial" {
		show.Kind = kind
	}
	return show
}

// episode reads what the feed says of an episode from the fields of its page; nil for a page without audio.
func (e *Env) episode(pageModel *model.Model) *feedEpisode {
	fields := pageModel.Fields
	address, length, mediaType := e.feedAudio(fields["audio"])
	if address == "" {
		return nil
	}
	episode := &feedEpisode{
		Audio: address, AudioLength: length, AudioType: mediaType,
		Number:   wholeNumber(fields["episode"]),
		Season:   wholeNumber(fields["season"]),
		Image:    e.coverImage(fields["image"]),
		Chapters: e.Chapters(fields["chapters"]),
	}
	if seconds, ok := clockSeconds(fields["duration"]); ok && seconds > 0 {
		episode.Duration = strconv.Itoa(seconds)
	}
	if kind := optText(fields, "episode_type", ""); kind == "full" || kind == "trailer" || kind == "bonus" {
		episode.Kind = kind
	}
	if explicit, ok := fields["explicit"].(bool); ok {
		episode.Explicit = strconv.FormatBool(explicit)
	}
	return episode
}

// feedAudio is the file of an episode: a file of the site or of the library, whose length is known, or the address of
// one elsewhere, whose length is not (0, as the RSS Best Practices Profile asks then); its media type by its ending.
// "" for anything else, and for a file that is not there.
func (e *Env) feedAudio(target any) (address string, length int64, mediaType string) {
	text, _ := target.(string)
	if text = strings.TrimSpace(text); text == "" {
		return "", 0, ""
	}
	if sitePath, _, ok := e.mediaRef(text); ok {
		file := e.File(text)
		if address = e.absoluteMedia(e.MediaURL(text)); file == nil || address == "" {
			return "", 0, ""
		}
		return address, file.Bytes, enclosureType(sitePath)
	}
	parsed, err := url.Parse(text)
	if err != nil || parsed.Scheme != "https" && parsed.Scheme != "http" || parsed.Host == "" {
		return "", 0, ""
	}
	return text, 0, enclosureType(parsed.Path)
}

// enclosureType is the media type of the file of an episode as podcast apps take it: Apple names its own for AAC
// ("audio/x-m4a", not "audio/mp4"), and a file of an unknown kind is taken for MP3, the kind of most podcasts.
func enclosureType(name string) string {
	switch kind := media.ContentType(name); {
	case strings.EqualFold(path.Ext(name), ".m4a"):
		return "audio/x-m4a"
	case strings.HasPrefix(kind, "audio/") || strings.HasPrefix(kind, "video/"):
		return kind
	}
	return "audio/mpeg"
}

// coverImage is the absolute address of the cover of a show or of an episode: a square JPEG of a raster image of the
// site, as wide as the image variants allow (or the original where it is narrower); "" for anything else (SVG, a
// missing file) and without base_url.
func (e *Env) coverImage(target any) string {
	sitePath, _, ok := e.mediaRef(target)
	if !ok || !media.IsRaster(sitePath) {
		return ""
	}
	image, ok := e.pick(target, []string{"1:1"})
	if !ok {
		return e.absoluteMedia(e.MediaURL(target))
	}
	return e.absoluteMedia(e.sizedURL(target, image, coverWidth, "jpeg"))
}

// Chapter is a part of a recording: where it starts and what it is called.
type Chapter struct {
	Start int    // in seconds from the beginning
	Time  string // as people write it: "12:34", "1:02:03"
	Title string
}

// Chapters reads the chapters of a recording from a text with one a line, when it starts and its title ("0:00 Hello",
// "12:34 The interview", "1:02:03 – Goodbye"), in the order of their start; a line without a time is left out. A theme
// lists them to jump to:
//
//	{{range .Env.Chapters .Model.Fields.chapters}}<button data-start="{{.Start}}">{{.Time}} {{.Title}}</button>{{end}}
func (e *Env) Chapters(value any) []Chapter {
	text, _ := value.(string)
	var out []Chapter
	for line := range strings.Lines(text) {
		clock, title, _ := strings.Cut(strings.TrimSpace(line), " ")
		seconds, ok := clockSeconds(clock)
		title = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(title), "-–—:|"))
		if !ok || title == "" || len(out) > 0 && seconds <= out[len(out)-1].Start {
			continue
		}
		out = append(out, Chapter{Start: seconds, Time: clockText(seconds), Title: title})
	}
	return out
}

// clockSeconds reads a time on a clock of a recording ("42:17", "1:02:03", "0:05") or a number of seconds.
func clockSeconds(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, number >= 0
	case uint64:
		return int(number), true //nolint:gosec // a duration in seconds
	case float64:
		return int(number), number >= 0
	case string:
		parts := strings.Split(strings.TrimSpace(number), ":")
		if len(parts) > 3 {
			return 0, false
		}
		seconds := 0
		for i, part := range parts {
			n, err := strconv.Atoi(part)
			if err != nil || n < 0 || i > 0 && (n > 59 || len(part) != 2) {
				return 0, false
			}
			seconds = seconds*60 + n
		}
		return seconds, true
	}
	return 0, false
}

// clockText writes a number of seconds as a time of a recording: "12:34", "1:02:03".
func clockText(seconds int) string {
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

// pscTime writes a number of seconds as Podlove Simple Chapters wants it: "00:12:34".
func pscTime(seconds int) string {
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
}

// chapterLines are the chapters as lines of the text of an entry: Apple Podcasts and Spotify make a time in the text of
// an episode a link to that moment.
func (episode *feedEpisode) chapterLines() string {
	var lines []string
	for _, chapter := range episode.Chapters {
		lines = append(lines, chapter.Time+" "+chapter.Title)
	}
	return strings.Join(lines, "\n")
}

// wholeNumber writes a whole number of a field (the number of an episode); "" for anything else.
func wholeNumber(value any) string {
	switch number := value.(type) {
	case int:
		if number > 0 {
			return strconv.Itoa(number)
		}
	case uint64:
		if number > 0 {
			return strconv.FormatUint(number, 10)
		}
	case float64:
		if number > 0 && number == float64(int(number)) {
			return strconv.Itoa(int(number))
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(number)); err == nil && n > 0 {
			return strconv.Itoa(n)
		}
	}
	return ""
}

// writePodcast writes what the feed says of the show, after the description of the channel.
func writePodcast(out *strings.Builder, channel feedChannel, elem func(indent, tag, text string)) {
	show := channel.Podcast
	if show.Image != "" {
		out.WriteString(`  <itunes:image href="` + xmlAttr(show.Image) + `"/>` + "\n")
		out.WriteString("  <image>\n")
		elem("    ", "url", show.Image)
		elem("    ", "title", channel.Title)
		elem("    ", "link", channel.Link)
		out.WriteString("  </image>\n")
	}
	elem("  ", "itunes:author", show.Author)
	if show.Email != "" {
		out.WriteString("  <itunes:owner>\n")
		elem("    ", "itunes:name", show.Author)
		elem("    ", "itunes:email", show.Email)
		out.WriteString("  </itunes:owner>\n")
	}
	if show.Category != "" {
		out.WriteString(`  <itunes:category text="` + xmlAttr(show.Category) + `"`)
		if show.Subcategory != "" {
			out.WriteString(">\n" + `    <itunes:category text="` + xmlAttr(show.Subcategory) + `"/>` + "\n")
			out.WriteString("  </itunes:category>\n")
		} else {
			out.WriteString("/>\n")
		}
	}
	elem("  ", "itunes:explicit", show.Explicit)
	elem("  ", "itunes:type", show.Kind)
	elem("  ", "copyright", show.Copyright)
}

// writeEpisode writes what the feed says of an episode, after the text of its entry: the file, and what podcast apps
// show of it.
func writeEpisode(out *strings.Builder, episode *feedEpisode, elem func(indent, tag, text string)) {
	out.WriteString(`    <enclosure url="` + xmlAttr(episode.Audio) + `" length="` +
		strconv.FormatInt(episode.AudioLength, 10) + `" type="` + xmlAttr(episode.AudioType) + `"/>` + "\n")
	elem("    ", "itunes:duration", episode.Duration)
	elem("    ", "itunes:episode", episode.Number)
	elem("    ", "itunes:season", episode.Season)
	elem("    ", "itunes:episodeType", episode.Kind)
	elem("    ", "itunes:explicit", episode.Explicit)
	if episode.Image != "" {
		out.WriteString(`    <itunes:image href="` + xmlAttr(episode.Image) + `"/>` + "\n")
	}
	if len(episode.Chapters) > 0 {
		out.WriteString(`    <psc:chapters version="1.2">` + "\n")
		for _, chapter := range episode.Chapters {
			out.WriteString(`      <psc:chapter start="` + pscTime(chapter.Start) + `"`)
			out.WriteString(` title="` + xmlAttr(chapter.Title) + `"/>` + "\n")
		}
		out.WriteString("    </psc:chapters>\n")
	}
}
