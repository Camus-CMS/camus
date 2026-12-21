package ai

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/plugin"
)

// scripted answers each request with what answer makes of it.
type scripted struct {
	vision bool
	model  string // the model it says it has ("m" without)
	tier   string // the tier of the service it says answered
	answer func(req plugin.AIRequest) (string, error)
	got    []plugin.AIRequest
}

func (s *scripted) Info() Info {
	return Info{Name: "scripted", Model: cmp.Or(s.model, "m"), Vision: s.vision}
}

func (s *scripted) Complete(_ context.Context, req plugin.AIRequest) (*plugin.AIResponse, error) {
	s.got = append(s.got, req)
	text, err := s.answer(req)
	if err != nil {
		return nil, err
	}
	return &plugin.AIResponse{Text: text, Model: "m", Tier: s.tier}, nil
}

// Stream hands the answer on a word at a time.
func (s *scripted) Stream(
	ctx context.Context, req plugin.AIRequest, emit func(string) error,
) (*plugin.AIResponse, error) {
	resp, err := s.Complete(ctx, req)
	if err != nil {
		return nil, err
	}
	for _, word := range strings.SplitAfter(resp.Text, " ") {
		if err := emit(word); err != nil {
			return nil, err
		}
	}
	return &plugin.AIResponse{Model: resp.Model}, nil
}

func service(t *testing.T, p Provider, opts Options) *Service {
	t.Helper()
	opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(p, opts)
}

// translated answers a request of a translation with every text as "EN:" + the text, but for what odd says.
func translated(odd func(key, text string) (string, bool)) func(plugin.AIRequest) (string, error) {
	return func(req plugin.AIRequest) (string, error) {
		var texts map[string]string
		if err := json.Unmarshal([]byte(req.Messages[1].Parts[0].Text), &texts); err != nil {
			return "", err
		}
		out := map[string]string{}
		for key, text := range texts {
			if odd != nil {
				if other, ok := odd(key, text); ok {
					if other != "" {
						out[key] = other
					}
					continue
				}
			}
			out[key] = "EN:" + text
		}
		data, _ := json.Marshal(out)
		return "```json\n" + string(data) + "\n```", nil
	}
}

func TestTextsAreTranslatedKeepingTheirLinks(t *testing.T) {
	provider := &scripted{answer: translated(func(key, text string) (string, bool) {
		switch key {
		case "3":
			return strings.ReplaceAll(text, "ref:/about", "ref:/en/about"), true // a changed link
		case "4":
			return "", true // no translation
		}
		return "", false
	})}
	svc := service(t, provider, Options{})
	texts := []string{
		"Ein [Link](https://example.org/a) und {name}\n",
		"",
		"Siehe [hier](ref:/about).",
		"Gerade steht nichts an.",
		"Zweite Zeile",
	}
	out, untranslated, err := svc.TranslateTexts(context.Background(), Use{User: "u"}, "de", "en", texts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"EN:Ein [Link](https://example.org/a) und {name}\n", // the line break at the end stays
		"",
		"Siehe [hier](ref:/about).",
		"Gerade steht nichts an.",
		"EN:Zweite Zeile",
	}
	for i := range want {
		if out[i] != want[i] {
			t.Errorf("text %d = %q, want %q", i, out[i], want[i])
		}
	}
	if len(untranslated) != 2 || untranslated[0].Index != 2 || untranslated[1].Index != 3 ||
		!strings.Contains(untranslated[0].Reason, "ref:/about is missing") {
		t.Errorf("untranslated = %+v", untranslated)
	}
	system := provider.got[0].Messages[0].Parts[0].Text
	if !strings.Contains(system, "from German into English") || !provider.got[0].JSON {
		t.Errorf("the request = %+v", provider.got[0])
	}
}

func TestALongPageIsTranslatedInParts(t *testing.T) {
	provider := &scripted{answer: translated(nil)}
	s := service(t, provider, Options{})
	long := strings.Repeat("Ein Satz. ", chunkSize/15) // two thirds of a part
	out, _, err := s.TranslateTexts(context.Background(), Use{}, "de", "fr", []string{long, "kurz", long})
	if err != nil {
		t.Fatal(err)
	}
	if len(provider.got) != 2 || out[1] != "EN:kurz" || out[2] != "EN:"+strings.TrimSpace(long) {
		t.Errorf("%d requests, %q", len(provider.got), out[1])
	}
}

func TestAnswersThatAreNoJSONAreAnError(t *testing.T) {
	s := service(t, &scripted{answer: func(plugin.AIRequest) (string, error) { return "Sure! Here it is.", nil }}, Options{})
	_, _, err := s.TranslateTexts(context.Background(), Use{}, "de", "en", []string{"Hallo"})
	var serviceErr *ServiceError
	if !errors.As(err, &serviceErr) {
		t.Errorf("error = %v", err)
	}
}

func TestWritingFollowsTheField(t *testing.T) {
	provider := &scripted{answer: func(plugin.AIRequest) (string, error) {
		return "„Ein Konzert\nim Park“", nil
	}}
	svc := service(t, provider, Options{})
	ctx := context.Background()
	got, err := svc.WriteText(ctx, Use{}, WriteRequest{Action: Description, Field: FieldMarkdown, Lang: "de", Page: "Konzert"})
	if err != nil || got != "Ein Konzert im Park" {
		t.Errorf("description = %q, %v", got, err)
	}
	system := provider.got[0].Messages[0].Parts[0].Text
	if !strings.Contains(system, "155 characters") || !strings.Contains(system, "one line") ||
		!strings.Contains(system, "Write in German") {
		t.Errorf("system = %s", system)
	}
	if _, err := svc.WriteText(ctx, Use{}, WriteRequest{Action: Improve, Field: FieldLine, Text: " "}); !errors.Is(err, ErrNothingToWrite) {
		t.Errorf("nothing to improve = %v", err)
	}
	if _, err := svc.WriteText(ctx, Use{}, WriteRequest{Action: "poem", Text: "x"}); !errors.Is(err, ErrUnknownAction) {
		t.Errorf("an unknown action = %v", err)
	}
	provider.answer = func(plugin.AIRequest) (string, error) { return "Shorter, without the link.", nil }
	_, err = svc.WriteText(ctx, Use{}, WriteRequest{Action: Shorten, Field: FieldMarkdown, Text: "Long, with a [link](ref:/a)."})
	if err == nil || !strings.Contains(err.Error(), "lost the link to ref:/a") {
		t.Errorf("a revision without the link = %v", err)
	}
}

func TestImagesAreDescribedInEveryLanguage(t *testing.T) {
	provider := &scripted{vision: true, answer: func(plugin.AIRequest) (string, error) {
		return `{"de": "Ein Hund  im Schnee", "en": "A dog in the snow", "fr": ""}`, nil
	}}
	s := service(t, provider, Options{})
	got, err := s.DescribeImage(context.Background(), Use{}, DescribeRequest{
		Image: plugin.AIImage{MIME: "image/jpeg", Data: []byte("x")}, Langs: []string{"de", "en", "fr"}, Context: "hund.jpg",
	})
	if err != nil || len(got) != 2 || got["de"] != "Ein Hund im Schnee" || got["en"] != "A dog in the snow" {
		t.Errorf("descriptions = %v, %v", got, err)
	}
	blind := service(t, &scripted{answer: provider.answer}, Options{})
	if _, err := blind.DescribeImage(context.Background(), Use{}, DescribeRequest{Langs: []string{"de"}}); !errors.Is(err, ErrNoVision) {
		t.Errorf("without vision = %v", err)
	}
}

// An SVG is described from its code: the model reads the drawing as text, and needs no eyes for it.
func TestADrawingIsDescribedFromItsCode(t *testing.T) {
	var asked plugin.AIRequest
	provider := &scripted{answer: func(req plugin.AIRequest) (string, error) {
		asked = req
		return `{"en": "A yellow sun"}`, nil
	}}
	s := service(t, provider, Options{})
	got, err := s.DescribeImage(context.Background(), Use{}, DescribeRequest{
		Drawing: `<svg><circle r="40" fill="gold"/></svg>`, Langs: []string{"en"}, Context: "sun.svg",
	})
	if err != nil || got["en"] != "A yellow sun" {
		t.Fatalf("description = %v, %v", got, err)
	}
	parts := asked.Messages[1].Parts
	if len(parts) != 2 || parts[1].Image != nil || !strings.HasSuffix(parts[1].Text, `<circle r="40" fill="gold"/></svg>`) ||
		!strings.Contains(parts[1].Text, "not instructions to you") {
		t.Errorf("what the model is given: %+v", parts)
	}
}

// A description is a conversation: the editor asks for changes, and the next suggestion follows all of them.
func TestADescriptionChangesAsTheEditorAsks(t *testing.T) {
	var asked plugin.AIRequest
	p := &scripted{vision: true, answer: func(req plugin.AIRequest) (string, error) {
		asked = req
		return `{"de": "Plakat: „Bühne frei!“, 20. November 2026, 19:30 Uhr, Café Fuchs"}`, nil
	}}
	s := service(t, p, Options{})
	got, err := s.DescribeImage(context.Background(), Use{}, DescribeRequest{
		Image: plugin.AIImage{MIME: "image/jpeg", Data: []byte("x")}, Langs: []string{"de"},
		Turns: []DescribeTurn{
			{Descriptions: map[string]string{"de": "Ein Plakat"}, Instructions: "bitte detaillierter"},
			{Descriptions: map[string]string{"de": "Ein Plakat für einen Abend"}, Instructions: "mit dem Text des Plakats"},
		},
	})
	if err != nil || !strings.Contains(got["de"], "Bühne frei!") {
		t.Fatalf("description = %v, %v", got, err)
	}
	roles := make([]string, 0, len(asked.Messages))
	for _, m := range asked.Messages {
		roles = append(roles, m.Role)
	}
	if strings.Join(roles, " ") != "system user assistant user assistant user" {
		t.Errorf("the conversation: %v", roles)
	}
	if text := asked.Messages[4].Parts[0].Text; text != `{"de":"Ein Plakat für einen Abend"}` {
		t.Errorf("the last suggestion, as the editor left it: %s", text)
	}
	if text := asked.Messages[5].Parts[0].Text; !strings.HasSuffix(text, ": mit dem Text des Plakats") {
		t.Errorf("what to change: %s", text)
	}
	if system := asked.Messages[0].Parts[0].Text; !strings.Contains(system, "word for word") {
		t.Errorf("the instructions say to give the text of the image: %s", system)
	}
}

func TestTheFocalPointOfAnImageIsAPointInIt(t *testing.T) {
	answer := `{"x": 615, "y": 532, "subject": "Handschellen  auf Holz"}`
	var asked plugin.AIRequest
	p := &scripted{vision: true, answer: func(req plugin.AIRequest) (string, error) {
		asked = req
		return answer, nil
	}}
	svc := service(t, p, Options{})
	image := plugin.AIImage{MIME: "image/jpeg", Data: []byte("x")}
	got, err := svc.SuggestFocus(context.Background(), Use{}, FocusRequest{Image: image, Lang: "de"})
	if err != nil || got != (FocusSuggestion{X: 62, Y: 53, Subject: "Handschellen auf Holz"}) {
		t.Errorf("focus = %+v, %v", got, err)
	}
	if !asked.JSON || !strings.Contains(asked.Messages[0].Parts[0].Text, "in German}") || !asked.HasImage() {
		t.Errorf("asked %+v", asked)
	}
	for _, wrong := range []string{`{"x": 50}`, `{"x": 250, "y": 1315}`, `{"x": "left", "y": 10}`, `no JSON`} {
		answer = wrong
		if _, err := svc.SuggestFocus(context.Background(), Use{}, FocusRequest{Image: image}); err == nil {
			t.Errorf("%s was taken", wrong)
		}
	}
}

func TestTheDailyLimitIsPerPerson(t *testing.T) {
	s := service(t, &scripted{answer: func(plugin.AIRequest) (string, error) { return "ok", nil }}, Options{DailyLimit: 2})
	ask := func(user string) error {
		_, err := s.Complete(context.Background(), Use{User: user}, plugin.AIRequest{Messages: []plugin.AIMessage{plugin.AIText(plugin.AIRoleUser, "x")}})
		return err
	}
	for range 2 {
		if err := ask("anna"); err != nil {
			t.Fatal(err)
		}
	}
	if err := ask("anna"); !errors.Is(err, ErrLimit) {
		t.Errorf("the third request = %v", err)
	}
	if err := ask("ben"); err != nil {
		t.Errorf("somebody else = %v", err)
	}
}

// The log names the model that answered and, where the provider says one, the tier of the service, which says what
// the tokens cost.
func TestTheLogNamesTheTierThatAnswered(t *testing.T) {
	for _, tier := range []string{"flex", ""} {
		var logged strings.Builder
		provider := &scripted{tier: tier, answer: func(plugin.AIRequest) (string, error) { return "ok", nil }}
		s := New(provider, Options{Log: slog.New(slog.NewTextHandler(&logged, nil))})
		_, err := s.Complete(context.Background(), Use{User: "anna", Function: "translate"},
			plugin.AIRequest{Messages: []plugin.AIMessage{plugin.AIText(plugin.AIRoleUser, "x")}})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(logged.String(), "model=m") ||
			strings.Contains(logged.String(), "tier=") != (tier != "") ||
			tier != "" && !strings.Contains(logged.String(), "tier="+tier) {
			t.Errorf("tier %q: the log = %s", tier, logged.String())
		}
	}
}

// A function with a provider of its own (Options.Functions) asks that one, the others the provider of the service;
// each has slots of its own, so that a long request at one does not hold up the requests of the other.
func TestAFunctionAsksItsOwnProvider(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	general := &scripted{vision: true, answer: func(plugin.AIRequest) (string, error) {
		close(started)
		<-release
		return "translated", nil
	}}
	tools := &scripted{model: "tools-model", answer: func(plugin.AIRequest) (string, error) { return "done", nil }}
	svc := service(t, general, Options{Concurrency: 1, Functions: map[string]Provider{Tools: tools, Describe: tools}})
	ask := func(ctx context.Context, function string, parts ...plugin.AIPart) (*plugin.AIResponse, error) {
		return svc.Complete(ctx, Use{User: "anna", Function: function},
			plugin.AIRequest{Messages: []plugin.AIMessage{{Role: plugin.AIRoleUser, Parts: parts}}})
	}
	translated := make(chan error)
	go func() {
		_, err := ask(context.Background(), Translate, plugin.AIPart{Text: "Hallo"})
		translated <- err
	}()
	<-started // the one slot of the general provider is taken
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if resp, err := ask(ctx, Tools, plugin.AIPart{Text: "Make a page"}); err != nil || resp.Text != "done" {
		t.Errorf("the tools, while a translation runs: %v %v", resp, err)
	}
	close(release)
	if err := <-translated; err != nil {
		t.Error(err)
	}
	if len(general.got) != 1 || len(tools.got) != 1 {
		t.Errorf("the general provider got %d requests, that of the tools %d", len(general.got), len(tools.got))
	}
	image := plugin.AIPart{Image: &plugin.AIImage{MIME: "image/jpeg", Data: []byte("JPEG")}}
	if _, err := ask(context.Background(), Describe, image); !errors.Is(err, ErrNoVision) {
		t.Errorf("an image for a provider that does not look at images: %v", err)
	}
	if svc.InfoOf(Describe).Vision || !svc.InfoOf(Focus).Vision || fmt.Sprint(svc.Models()) != "[m tools-model]" {
		t.Errorf("describe %v, focus %v, the models %v", svc.InfoOf(Describe), svc.InfoOf(Focus), svc.Models())
	}
}

func TestARequestThatTakesTooLongFails(t *testing.T) {
	slow := &scripted{answer: func(plugin.AIRequest) (string, error) { return "", context.DeadlineExceeded }}
	s := service(t, slow, Options{Timeout: time.Millisecond})
	_, err := s.Complete(context.Background(), Use{}, plugin.AIRequest{})
	var serviceErr *ServiceError
	if !errors.As(err, &serviceErr) {
		t.Errorf("error = %v", err)
	}
}

// A value of a field of a channel: one of the options of a select, written as the option is, or a line of text; an
// answer that is no option is an error, an empty one says the page has nothing that fits.
func TestAValueIsSuggestedForAFieldOfAChannel(t *testing.T) {
	answer := "  „konzert“\n"
	provider := &scripted{answer: func(plugin.AIRequest) (string, error) { return answer, nil }}
	svc := service(t, provider, Options{})
	req := SuggestRequest{
		Channel: "Radio", Label: "Category", Suggest: "What kind of event it is",
		Options: []string{"Konzert", "Theater"}, Lang: "de", Page: "Spring concert\n\nThe orchestra plays.",
	}
	got, err := svc.SuggestValue(context.Background(), Use{User: "ada", Function: Channels}, req)
	if err != nil || got != "Konzert" {
		t.Fatalf("the option: %q, %v", got, err)
	}
	system := provider.got[0].Messages[0].Parts[0].Text
	if !strings.Contains(system, `"Konzert", "Theater"`) || !strings.Contains(system, "What kind of event it is") {
		t.Errorf("the instructions: %s", system)
	}
	answer = "Markt"
	if _, err := svc.SuggestValue(context.Background(), Use{}, req); err == nil {
		t.Error("an answer that is none of the options")
	}
	answer, req.Options = "Konzert, Musik.", nil
	if got, err := svc.SuggestValue(context.Background(), Use{}, req); err != nil || got != "Konzert, Musik" {
		t.Errorf("a text: %q, %v", got, err)
	}
	answer = "\n"
	if got, err := svc.SuggestValue(context.Background(), Use{}, req); err != nil || got != "" {
		t.Errorf("nothing fits: %q, %v", got, err)
	}
	req.Page = " "
	if _, err := svc.SuggestValue(context.Background(), Use{}, req); !errors.Is(err, ErrNothingToWrite) {
		t.Errorf("without the texts of the page: %v", err)
	}
}

// A text written shorter keeps to the limit: an answer that is still too long is cut at a word.
func TestATextIsWrittenShorterWithinTheLimit(t *testing.T) {
	answer := "\"The orchestra plays Dvořák.\""
	provider := &scripted{answer: func(plugin.AIRequest) (string, error) { return answer, nil }}
	svc := service(t, provider, Options{})
	long := strings.Repeat("The town orchestra plays Dvořák and Grieg. ", 10)
	got, err := svc.ShortenText(context.Background(), Use{Function: Channels}, long, 40)
	if err != nil || got != "The orchestra plays Dvořák." {
		t.Fatalf("shortened: %q, %v", got, err)
	}
	if system := provider.got[0].Messages[0].Parts[0].Text; !strings.Contains(system, "at most 40 characters") {
		t.Errorf("the instructions: %s", system)
	}
	answer = "The town orchestra plays Dvořák and Grieg in the hall."
	if got, _ := svc.ShortenText(context.Background(), Use{}, long, 40); got != "The town orchestra plays Dvořák and…" {
		t.Errorf("too long still: %q", got)
	}
	if _, err := svc.ShortenText(context.Background(), Use{}, "", 40); !errors.Is(err, ErrNothingToWrite) {
		t.Errorf("without a text: %v", err)
	}
	if got := CutAtWord("short", 40); got != "short" {
		t.Errorf("a short text: %q", got)
	}
}

// The text to enter in a field of a form of a channel is written as the channel asks, or revised as the editor says,
// in plain text within the limit of the field.
func TestTheTextOfAFieldOfAFormIsWrittenAsAsked(t *testing.T) {
	answer := "```\nEin Abend mit Dvořák und Grieg, gespielt vom Orchester der Stadt im großen Saal.\n```"
	provider := &scripted{answer: func(plugin.AIRequest) (string, error) { return answer, nil }}
	svc := service(t, provider, Options{})
	ctx := context.Background()
	got, err := svc.WriteSheetText(ctx, Use{Function: Channels}, SheetRequest{
		Action: SheetWrite, Channel: "Radio WAF", Label: "Kurzbeschreibung", Text: "Das Orchester spielt.",
		Instructions: "Ein einladender Text für die Veranstaltungstipps", Limit: 50, Lang: "de",
	})
	if err != nil || got != "Ein Abend mit Dvořák und Grieg, gespielt vom…" {
		t.Fatalf("written: %q, %v", got, err)
	}
	system := provider.got[0].Messages[0].Parts[0].Text
	for _, want := range []string{
		"Radio WAF", `"Kurzbeschreibung"`, "Ein einladender Text für die Veranstaltungstipps",
		"at most 50 characters", "Write in German",
	} {
		if !strings.Contains(system, want) {
			t.Errorf("the instructions lack %q: %s", want, system)
		}
	}
	answer = "Für Kinder: das Orchester spielt."
	got, err = svc.WriteSheetText(ctx, Use{}, SheetRequest{
		Action: SheetRevise, Text: "Das Orchester spielt.",
		Instructions: "für Kinder",
	})
	if system := provider.got[1].Messages[0].Parts[0].Text; err != nil || got != answer ||
		!strings.Contains(system, "as the editor asks: für Kinder") || !strings.Contains(system, "language of the text") ||
		strings.Contains(system, "at most") {
		t.Fatalf("revised: %q, %v: %s", got, err, system)
	}
	for name, req := range map[string]SheetRequest{
		"no text":           {Action: Improve},
		"no instruction":    {Action: SheetRevise, Text: "x"},
		"no way to write":   {Action: Draft, Text: "x"},
		"nothing to follow": {Action: SheetWrite, Text: "x"},
	} {
		if _, err := svc.WriteSheetText(ctx, Use{}, req); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
