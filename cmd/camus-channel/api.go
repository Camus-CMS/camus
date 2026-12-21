package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/camus-cms/camus/plugin"
)

// An api: a place with a REST interface of its own, a ticket shop say, that the profile describes request by request
// (see API): each page that is sent goes there as the place wants it, and what it answers comes back: where the page
// is there, a value for a field of the page (the address of its shop), and, on the live servers, how it stands with
// the tickets.
//
//	api:
//	  base: https://shop.example/api/v1
//	  id: '{{slug 50 .Page.URL}}'
//	  create:   {method: POST,  url: /events/, body: '{"slug": {{json .ID}}, "name": {{json .Page.Title}}}'}
//	  update:   {method: PATCH, url: '/events/{{.ID}}/', body: '{"name": {{json .Page.Title}}}'}
//	  withdraw: {method: DELETE, url: '/events/{{.ID}}/'}
//	  answer:
//	    link: '{{.Answer.public_url}}'
//	  propose:
//	    - {field: ticket_url, value: '{{.Answer.public_url}}', label: The shop of the event}
//	  availability:
//	    url: '/events/{{.ID}}/availability/'
//	    sold_out: '{{not .Answer.available}}'
//	    left: '{{.Answer.left}}'
//	    few: 20

// API describes the REST interface of a place (an api). Every value but Base is a template of Go (text/template) with
// the functions of a sheet (see funcs) over apiData.
type API struct {
	// Base is the start of the addresses of the place (https://, or http:// for a service beside the server). The
	// address of each request lies below its host: what the editors enter never sends a request, or the token,
	// elsewhere.
	Base string `yaml:"base"`
	// Headers are sent with each request. Where the profile names a token (token_env) and none of them is
	// Authorization, the token goes as "Authorization: Bearer"; .Token is the token here, and only here.
	Headers map[string]string `yaml:"headers"`
	// ID is the ID of the page there, where it follows from the page (its address, say): the live servers ask for
	// the availability by it. It may use the address, the link, the type, the title and the language of the page, the
	// values of the channel and the site, since the live servers know no more of a page.
	ID string `yaml:"id"`
	// Create puts a page there that is not there yet; Update changes it there (.ID is its ID there); Withdraw takes it
	// out. A place without Update gets Create for every change; one without Withdraw keeps what was sent.
	Create   *Request `yaml:"create"`
	Update   *Request `yaml:"update"`
	Withdraw *Request `yaml:"withdraw"`
	// Answer reads what the place answers to Create and Update (.Answer: its JSON).
	Answer Answer `yaml:"answer"`
	// Propose are values for fields of the page, from the answer: the editor offers each to take into the page (see
	// plugin.Note.Proposals).
	Propose []ProposalTemplate `yaml:"propose"`
	// Availability asks how it stands with the tickets of a page (see plugin.Channel.Availability).
	Availability *AvailabilityTemplate `yaml:"availability"`

	parsed map[string]*template.Template
}

// Request is a request of HTTP: its method (default POST), its address (below Base, or a whole one on its host) and
// its body (JSON; none where it is empty).
type Request struct {
	Method string `yaml:"method"`
	URL    string `yaml:"url"`
	Body   string `yaml:"body"`
}

// Answer reads what the place answers: the ID of the page there (default: the ID it was sent with), where it is there
// (the link of the note), how it stands (done, pending, todo, rejected; default done) and what the note says (default
// "Sent").
type Answer struct {
	ID    string `yaml:"id"`
	Link  string `yaml:"link"`
	State string `yaml:"state"`
	Text  string `yaml:"text"`
}

// ProposalTemplate is a value for a field of the page (its name, as the type of the page has it), and what the editor
// calls it; nothing is proposed where the value is empty.
type ProposalTemplate struct {
	Field string `yaml:"field"`
	Value string `yaml:"value"`
	Label string `yaml:"label"`
}

// AvailabilityTemplate asks the place how it stands with the tickets of a page: a request (method default GET), and
// from its answer whether they are sold out ("true"), how many are left (a number, "" where the place does not say)
// and where to buy them (Link, "" for the page's own link). Left is told while it is at most Few (0: always). MaxAge is
// for how many seconds an answer stands (default 60).
type AvailabilityTemplate struct {
	Method  string `yaml:"method"`
	URL     string `yaml:"url"`
	SoldOut string `yaml:"sold_out"`
	Left    string `yaml:"left"`
	Link    string `yaml:"link"`
	Few     int    `yaml:"few"`
	MaxAge  int    `yaml:"max_age"`
}

// functionAvailability is the name of the function of the availability (see plugin.Channel.Availability).
const functionAvailability = "availability"

// apiData is what the templates of an api see: what a sheet sees (see sheetData), the ID of the page there, what the
// place answered (.Answer) and, in the headers, the token.
type apiData struct {
	Page    plugin.Page
	LD      map[string]any
	Channel map[string]string
	Site    plugin.Site
	ID      string
	Answer  any
	Token   string
}

// checkAPI checks the api of a profile and parses its templates.
func (p *Profile) checkAPI() error {
	api := p.API
	if api == nil {
		return errors.New("api describes the interface of the place")
	}
	if !isWebAddress(api.Base, true) {
		return errors.New("api.base is where the interface is, https://… (or http://… for a service beside the server)")
	}
	if api.Create == nil {
		return errors.New("api.create puts a page there")
	}
	api.parsed = map[string]*template.Template{}
	texts := map[string]string{
		"api.id": api.ID, "api.answer.id": api.Answer.ID, "api.answer.link": api.Answer.Link,
		"api.answer.state": api.Answer.State, "api.answer.text": api.Answer.Text,
	}
	for name, value := range api.Headers {
		texts["the header "+name] = value
	}
	for name, req := range map[string]*Request{"create": api.Create, "update": api.Update, "withdraw": api.Withdraw} {
		if req == nil {
			continue
		}
		if strings.TrimSpace(req.URL) == "" {
			return fmt.Errorf("api.%s has no url", name)
		}
		texts["api."+name+".url"], texts["api."+name+".body"] = req.URL, req.Body
	}
	for i, proposal := range api.Propose {
		if !fieldName.MatchString(proposal.Field) {
			return fmt.Errorf("api.propose %d names no field (small letters, digits, _)", i+1)
		}
		texts[fmt.Sprintf("api.propose %d", i+1)] = proposal.Value
	}
	if len(api.Propose) > plugin.MaxProposals {
		return fmt.Errorf("api.propose has more than %d values", plugin.MaxProposals)
	}
	if avail := api.Availability; avail != nil {
		if strings.TrimSpace(avail.URL) == "" || (avail.SoldOut == "" && avail.Left == "") {
			return errors.New("api.availability asks at an url and reads sold_out or left from the answer")
		}
		if avail.MaxAge < 0 || avail.MaxAge > 86400 || avail.Few < 0 {
			return errors.New("api.availability: max_age is between 0 and 86400 seconds, few is not below 0")
		}
		texts["api.availability.url"], texts["api.availability.sold_out"] = avail.URL, avail.SoldOut
		texts["api.availability.left"], texts["api.availability.link"] = avail.Left, avail.Link
	}
	for _, name := range slices.Sorted(maps.Keys(texts)) {
		if texts[name] == "" {
			continue
		}
		parsed, err := template.New(name).Funcs(funcs).Option("missingkey=zero").Parse(texts[name])
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		api.parsed[texts[name]] = parsed
	}
	return nil
}

// fill is the value of a template of the api ("" for none), trimmed; an error where it cannot be made.
func (a *API) fill(text string, data apiData) (string, error) {
	if text == "" {
		return "", nil
	}
	parsed := a.parsed[text]
	if parsed == nil {
		return "", fmt.Errorf("the template %q was not parsed", text)
	}
	var out strings.Builder
	if err := parsed.Execute(&out, data); err != nil {
		return "", err
	}
	return strings.TrimSpace(strings.ReplaceAll(out.String(), "<no value>", "")), nil
}

// apiChannel is a channel that is an api.
type apiChannel struct {
	api   *API
	base  *url.URL
	token string
	http  *http.Client
}

func newAPIChannel(profile *Profile, env func(string) string) (*apiChannel, error) {
	base, err := url.Parse(profile.API.Base)
	if err != nil {
		return nil, err
	}
	channel := &apiChannel{api: profile.API, base: base, http: &http.Client{Timeout: 30 * time.Second}}
	if profile.TokenEnv != "" {
		if channel.token = strings.TrimSpace(env(profile.TokenEnv)); channel.token == "" {
			return nil, fmt.Errorf("the variable %s of the token is not set (pass_env)", profile.TokenEnv)
		}
	}
	return channel, nil
}

// errBroken is a template of the profile that cannot be made for a page; its text is probBroken.
var errBroken = errors.New("could not be made: the profile asks for something the page does not have")

// apiResponse is what the place answered: the status, the JSON (nil where it is none), and its message or first bytes.
type apiResponse struct {
	status  int
	answer  any
	message string
}

// call makes the request of the profile for the data and sends it; err is an error of the network or a template
// that cannot be made (errBroken).
func (c *apiChannel) call(ctx context.Context, req *Request, method string, data apiData) (apiResponse, error) {
	address, err := c.api.fill(req.URL, data)
	if err != nil {
		return apiResponse{}, fmt.Errorf("%w: %w", errBroken, err)
	}
	target, err := c.address(address)
	if err != nil {
		return apiResponse{}, fmt.Errorf("%w: %w", errBroken, err)
	}
	body, err := c.api.fill(req.Body, data)
	if err != nil {
		return apiResponse{}, fmt.Errorf("%w: %w", errBroken, err)
	}
	if body != "" && !json.Valid([]byte(body)) {
		return apiResponse{}, fmt.Errorf("%w: the body is no JSON: %s", errBroken, cut(body, 200))
	}
	httpReq, err := http.NewRequestWithContext(ctx, cmp.Or(strings.ToUpper(req.Method), method), target,
		bytes.NewReader([]byte(body)))
	if err != nil {
		return apiResponse{}, fmt.Errorf("%w: %w", errBroken, err)
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", "camus-channel/"+version)
	if body != "" {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	headers := data
	headers.Token = c.token
	for name, value := range c.api.Headers {
		filled, err := c.api.fill(value, headers)
		if err != nil {
			return apiResponse{}, fmt.Errorf("%w: the header %s: %w", errBroken, name, err)
		}
		httpReq.Header.Set(name, filled)
	}
	if c.token != "" && httpReq.Header.Get("Authorization") == "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return apiResponse{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	out := apiResponse{status: resp.StatusCode}
	if err := json.Unmarshal(raw, &out.answer); err != nil {
		out.answer = nil
	}
	out.message = messageOf(out.answer, raw)
	return out, nil
}

// address is the address of a request: below the base where it is a path, else a whole address on the host of the
// base.
func (c *apiChannel) address(address string) (string, error) {
	ref, err := url.Parse(address)
	if err != nil {
		return "", err
	}
	if !ref.IsAbs() && ref.Host == "" {
		joined := *c.base
		joined.Path = strings.TrimSuffix(c.base.Path, "/") + "/" + strings.TrimPrefix(ref.Path, "/")
		joined.RawPath = ""
		joined.RawQuery = ref.RawQuery
		ref = &joined
	}
	if ref.Scheme != c.base.Scheme || ref.Host != c.base.Host || strings.Contains(ref.Path, "/../") ||
		strings.HasSuffix(ref.Path, "/..") {
		return "", fmt.Errorf("the address %s is not below %s", ref.Redacted(), c.base.Redacted())
	}
	return ref.String(), nil
}

// messageOf is what an answer says: its message, detail or error, else its first bytes.
func messageOf(answer any, raw []byte) string {
	if object, ok := answer.(map[string]any); ok {
		for _, key := range []string{"message", "detail", "error"} {
			if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
				return cut(strings.TrimSpace(text), 500)
			}
		}
	}
	return strings.TrimSpace(cut(string(raw), 200))
}

// noteOfStatus is the note of an answer that does not take the page, and whether Camus is to send it again (a status
// that may go away): 429 and 5xx come again, 401, 403 and 404 fail (the profile or its token is wrong), another 4xx
// is a refusal, with what the answer says.
func noteOfStatus(resp apiResponse, data map[string]string) (*plugin.Note, error) {
	text := cmp.Or(resp.message, fmt.Sprintf("HTTP %d", resp.status))
	switch {
	case resp.status == http.StatusTooManyRequests || resp.status >= http.StatusInternalServerError:
		return nil, fmt.Errorf("the place answered %d: %s", resp.status, text)
	case resp.status == http.StatusUnauthorized || resp.status == http.StatusForbidden ||
		resp.status == http.StatusNotFound:
		return &plugin.Note{State: plugin.StateFailed, Text: text, Data: data}, nil
	}
	return &plugin.Note{State: plugin.StateRejected, Text: text, Data: data}, nil
}

// taken says whether the place took a request.
func taken(status int) bool { return status >= 200 && status < 300 }

// onPage puts a page that is sent or changed there, or changes it there, and takes out one that is withdrawn. The
// note keeps the ID of the page there (Data "id"), and only that ID a page changes or takes out: the ID that id makes
// of a page may be that of another (slug makes the same of /events-spring as of /events/spring), whose editors may be
// others, of another part or site.
func (c *apiChannel) onPage(ctx context.Context, event plugin.Event, page plugin.PageEvent) (plugin.EventReply, error) {
	data := apiData{Page: page.Page, LD: page.Page.JSONLD, Channel: page.Page.Channel, Site: page.Site}
	stored := ""
	if page.Page.Note != nil {
		stored = page.Page.Note.Data["id"]
	}
	computed, err := c.api.fill(c.api.ID, data)
	if err != nil {
		return plugin.EventReply{Note: brokenNote(err, stored)}, nil
	}
	switch event.Type {
	case plugin.EventPageWithdrawn:
		return c.withdraw(ctx, data, stored)
	case plugin.EventPagePublished, plugin.EventPageChanged:
		return c.put(ctx, data, stored, computed)
	}
	return plugin.EventReply{}, nil
}

// put puts the page there, or changes it there: one that was put there (stored) is changed, and put there again where
// it is gone; one that was not is put there by the ID that follows from it (computed). Where the place refuses that,
// the note says why: what is there by that ID may be another page's.
func (c *apiChannel) put(ctx context.Context, data apiData, stored, computed string) (plugin.EventReply, error) {
	keep := idData(stored)
	if stored != "" && c.api.Update != nil {
		data.ID = stored
		resp, err := c.call(ctx, c.api.Update, http.MethodPatch, data)
		if err != nil {
			return failure(err, keep)
		}
		if taken(resp.status) {
			return c.noteOfAnswer(data, resp)
		}
		if resp.status != http.StatusNotFound && resp.status != http.StatusGone {
			return replyOfStatus(resp, keep)
		}
	}
	data.ID = computed
	resp, err := c.call(ctx, c.api.Create, http.MethodPost, data)
	if err != nil {
		return failure(err, keep)
	}
	if taken(resp.status) {
		return c.noteOfAnswer(data, resp)
	}
	return replyOfStatus(resp, keep)
}

// withdraw takes the page out there by the ID it was put there with (id): the note goes once the place took it, or
// where the page is not there. A page without one, where the request names it, put nothing there.
func (c *apiChannel) withdraw(ctx context.Context, data apiData, id string) (plugin.EventReply, error) {
	if c.api.Withdraw == nil || (id == "" && (strings.Contains(c.api.Withdraw.URL, ".ID") ||
		strings.Contains(c.api.Withdraw.Body, ".ID"))) {
		return plugin.EventReply{Forget: true}, nil
	}
	data.ID = id
	resp, err := c.call(ctx, c.api.Withdraw, http.MethodDelete, data)
	if err != nil {
		return failure(err, idData(id))
	}
	if taken(resp.status) || resp.status == http.StatusNotFound || resp.status == http.StatusGone {
		return plugin.EventReply{Forget: true}, nil
	}
	return replyOfStatus(resp, idData(id))
}

// noteOfAnswer is the note of a page the place took: its ID there, where it is there, how it stands, and the values
// proposed for the page.
func (c *apiChannel) noteOfAnswer(data apiData, resp apiResponse) (plugin.EventReply, error) {
	data.Answer = resp.answer
	id, err := c.api.fill(c.api.Answer.ID, data)
	if err != nil {
		return plugin.EventReply{Note: brokenNote(err, data.ID)}, nil
	}
	note := &plugin.Note{State: plugin.StateDone, Text: noteSent, Data: idData(cmp.Or(id, data.ID))}
	link, _ := c.api.fill(c.api.Answer.Link, data)
	if isWebAddress(link, true) {
		note.Link = link
	}
	if state, _ := c.api.fill(c.api.Answer.State, data); slices.Contains(
		[]string{plugin.StateDone, plugin.StatePending, plugin.StateTodo, plugin.StateRejected}, state) {
		note.State = state
	}
	if text, _ := c.api.fill(c.api.Answer.Text, data); text != "" {
		note.Text = cut(text, 500)
	}
	for _, proposal := range c.api.Propose {
		value, err := c.api.fill(proposal.Value, data)
		if err != nil || value == "" {
			continue
		}
		note.Proposals = append(note.Proposals, plugin.Proposal{
			Field: proposal.Field, Value: value, Label: proposal.Label,
		})
	}
	return plugin.EventReply{Note: note}, nil
}

// idData is the data of a note with the ID of the page there; nil for none.
func idData(id string) map[string]string {
	if id == "" {
		return nil
	}
	return map[string]string{"id": id}
}

// failure is the answer to an error of a request: a note that fails for a template that cannot be made, else the
// error, so that Camus sends the event again later.
func failure(err error, data map[string]string) (plugin.EventReply, error) {
	if errors.Is(err, errBroken) {
		text := probBroken + strings.TrimPrefix(err.Error(), errBroken.Error()) // the note says it as the profile does
		return plugin.EventReply{Note: &plugin.Note{State: plugin.StateFailed, Text: cut(text, 500), Data: data}}, nil
	}
	return plugin.EventReply{}, err
}

// replyOfStatus is the answer to a status that does not take the page (see noteOfStatus).
func replyOfStatus(resp apiResponse, data map[string]string) (plugin.EventReply, error) {
	note, err := noteOfStatus(resp, data)
	if err != nil {
		return plugin.EventReply{}, err
	}
	return plugin.EventReply{Note: note}, nil
}

// brokenNote is the note of a page for which a template of the profile cannot be made.
func brokenNote(err error, id string) *plugin.Note {
	return &plugin.Note{State: plugin.StateFailed, Text: cut(probBroken+": "+err.Error(), 500), Data: idData(id)}
}

// availability tells how it stands with the tickets of a page (see plugin.Channel.Availability): the page comes with
// its address, link, type, title and the values of the channel, as the live servers know it. A page that is not there
// tells nothing.
func (c *apiChannel) availability(ctx context.Context, req plugin.FunctionRequest) (plugin.FunctionResult, error) {
	avail := c.api.Availability
	text := func(key string) string { value, _ := req.Args[key].(string); return value }
	data := apiData{
		Page: plugin.Page{
			URL: text(plugin.ArgURL), Link: text(plugin.ArgLink), Type: text(plugin.ArgType),
			Title: text(plugin.ArgTitle), Language: req.Language,
		},
		Channel: map[string]string{}, Site: req.Site,
	}
	if values, ok := req.Args[plugin.ArgChannel].(map[string]any); ok {
		for name, value := range values {
			data.Channel[name] = asText(value)
		}
	}
	id, err := c.api.fill(c.api.ID, data)
	if err != nil {
		return plugin.FunctionResult{}, plugin.Permanent(err)
	}
	data.ID = id
	resp, err := c.call(ctx, &Request{Method: avail.Method, URL: avail.URL}, http.MethodGet, data)
	switch {
	case err != nil:
		return plugin.FunctionResult{}, err
	case resp.status == http.StatusNotFound || resp.status == http.StatusGone:
		return plugin.FunctionResult{Value: nil}, nil
	case !taken(resp.status):
		return plugin.FunctionResult{}, fmt.Errorf("the place answered %d: %s", resp.status, resp.message)
	}
	data.Answer = resp.answer
	out := plugin.Availability{}
	soldOut, err := c.api.fill(avail.SoldOut, data)
	if err != nil {
		return plugin.FunctionResult{}, err
	}
	out.SoldOut, _ = strconv.ParseBool(soldOut)
	if left, err := c.api.fill(avail.Left, data); err == nil && !out.SoldOut {
		if number, err := strconv.ParseFloat(left, 64); err == nil && number >= 1 &&
			(avail.Few == 0 || number <= float64(avail.Few)) {
			out.Left = int(number)
		}
	}
	if link, err := c.api.fill(avail.Link, data); err == nil && isWebAddress(link, true) {
		out.URL = link
	}
	if !out.SoldOut && out.Left == 0 && out.URL == "" {
		return plugin.FunctionResult{Value: nil}, nil
	}
	return plugin.FunctionResult{Value: out}, nil
}
