package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// The store of a plugin (Manifest.Store): collections of documents that Camus keeps for it, in the storage of the
// plugins of the editorial server (plugin_data), where it keeps their notes and their events as well, so that they
// outlast a restart, an update and a move of the plugin to another place, and are the same for every replica. A plugin
// reads and writes them through the API of Camus, at the address of EnvAPI, with the token of EnvToken:
//
//	GET    /v1alpha1/store/{collection}/{key}   a document (Document), 404 where there is none
//	PUT    /v1alpha1/store/{collection}/{key}   writes the JSON of the body as its data (→ Document, without the data)
//	DELETE /v1alpha1/store/{collection}/{key}   removes it (204; 404 where there is none)
//	POST   /v1alpha1/query/{collection}         the documents a Query asks for (→ QueryResult)
//
// A write may be conditional, as HTTP has it: If-Match: "3" writes or removes the document only while its version is
// 3, If-None-Match: * writes it only where there is none; else the answer is 412. So two that change a document at the
// same time lose no change: the second one reads it again and tries anew.
//
// A collection names its indexes: the fields at the top of its documents by which a Query selects and orders them.
// Camus keeps a document in a file of its own, and holds a collection in memory once it is used, where a query looks
// through it; hence the limits below. The store
// is the editorial server's: the plugins it runs reach it in what they do for its events, actions, checks and
// schedules. A live server serves none, and Camus gives a plugin it runs there no EnvAPI.

// EnvAPI is where a plugin reaches the API of Camus: "unix:/path/to.sock" for a plugin the editorial server starts
// itself (exec), an address such as https://editorial.example.org/_camus/plugin-api/<name> for a sidecar or a service,
// which its operator sets. The requests carry the token of EnvToken.
const EnvAPI = "CAMUS_API"

// The paths of the API of Camus for the store (see above).
const (
	PathStore = "/v1alpha1/store/" // + the collection + "/" + the key
	PathQuery = "/v1alpha1/query/" // + the collection
)

// Store names the collections of the store of a plugin.
type Store struct {
	Collections []Collection `json:"collections"`
}

// Collection is a part of the store of a plugin: documents of one kind, each by a key of its own.
type Collection struct {
	Name        string `json:"name"` // small letters, digits, "_" and "-"
	Description string `json:"description,omitempty"`
	// Indexes are the fields at the top of its documents by which a Query selects and orders them (letters, digits
	// and "_"): a text, a number or true or false.
	Indexes []string `json:"indexes,omitempty"`
}

// Document is a document of a collection.
type Document struct {
	Key string `json:"key"`
	// Version is 1 when it is written first, and one more at each write.
	Version int64     `json:"version"`
	Updated time.Time `json:"updated"`
	// Data is what the plugin wrote, a JSON object.
	Data json.RawMessage `json:"data,omitempty"`
}

// Query asks a collection for documents: those for which every condition of Where holds and whose key begins with
// KeyPrefix, in the order of Order, at most Limit of them.
type Query struct {
	Where     []Condition `json:"where,omitempty"`
	KeyPrefix string      `json:"key_prefix,omitempty"`
	// Order is an index to order them by, a "-" before it for the highest first; default their keys. Documents
	// without the field come last.
	Order string `json:"order,omitempty"`
	// Limit is how many come at most (default 100, at most MaxQuery); Cursor goes on where the result before ended.
	Limit  int    `json:"limit,omitempty"`
	Cursor string `json:"cursor,omitempty"`
}

// Condition is a condition of a Query on an index of the collection: its Field compared with Value by Op. A text is
// compared with a text, a number with a number; a document without the field meets no condition but OpNe.
type Condition struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	// Value is a text, a number or true or false; for OpIn a list of them; for OpPrefix a text.
	Value any `json:"value"`
}

// The operators of a Condition.
const (
	OpEq     = "eq"
	OpNe     = "ne"
	OpLt     = "lt"
	OpLte    = "lte"
	OpGt     = "gt"
	OpGte    = "gte"
	OpIn     = "in"
	OpPrefix = "prefix"
)

// Ops are the operators of a Condition.
var Ops = []string{OpEq, OpNe, OpLt, OpLte, OpGt, OpGte, OpIn, OpPrefix}

// QueryResult are the documents a Query found, and the cursor to ask for the next ones ("" where none follow).
type QueryResult struct {
	Documents []Document `json:"documents"`
	Cursor    string     `json:"cursor,omitempty"`
}

// The limits of a store: the bytes of the data of a document and of a key, the documents of a collection and the
// bytes of all of them, the collections of a plugin and the documents a query answers.
const (
	MaxDocument    = 64 << 10
	MaxKey         = 256
	MaxDocuments   = 10000
	MaxCollection  = 16 << 20
	MaxCollections = 20
	MaxQuery       = 1000
)

// ErrNotFound is a document that is not there; ErrConflict a conditional write whose condition did not hold (412);
// ErrNoAPI a plugin that Camus gives no API (EnvAPI is not set).
var (
	ErrNotFound = errors.New("the document is not there")
	ErrConflict = errors.New("the document is not as the write expected")
	ErrNoAPI    = errors.New("no API of Camus here (" + EnvAPI + " is not set)")
)

// StoreClient reaches the store of a plugin in Camus.
type StoreClient struct {
	base  string
	token string
	http  *http.Client
}

// OpenStore is the store of the plugin, at the address of EnvAPI with the token of EnvToken, as Camus gives them a
// plugin it starts, and as the operator of a sidecar or a service sets them; ErrNoAPI where EnvAPI is not set.
func OpenStore() (*StoreClient, error) {
	api := os.Getenv(EnvAPI)
	if api == "" {
		return nil, ErrNoAPI
	}
	return StoreAt(api, os.Getenv(EnvToken))
}

// StoreAt is the store of the plugin at api ("unix:/path", http://…, https://…), reached with token.
func StoreAt(api, token string) (*StoreClient, error) {
	out := &StoreClient{token: token}
	toCamus := http.DefaultTransport.(*http.Transport).Clone()
	if socket, ok := strings.CutPrefix(api, "unix:"); ok {
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		toCamus.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socket)
		}
		toCamus.Proxy = nil
		out.base = "http://camus"
	} else {
		parsed, err := url.Parse(api)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, fmt.Errorf("%s: no address of the API of Camus: %q", EnvAPI, api)
		}
		out.base = strings.TrimRight(api, "/")
	}
	out.http = &http.Client{Transport: toCamus, Timeout: 30 * time.Second}
	return out, nil
}

// Get is the document of the collection at key; ErrNotFound where there is none.
func (s *StoreClient) Get(ctx context.Context, collection, key string) (*Document, error) {
	var doc Document
	if err := s.do(ctx, http.MethodGet, s.document(collection, key), nil, nil, &doc); err != nil {
		return nil, err
	}
	return &doc, nil
}

// Put writes data (any value that becomes a JSON object) as the document of the collection at key, whatever is there.
func (s *StoreClient) Put(ctx context.Context, collection, key string, data any) (*Document, error) {
	return s.put(ctx, collection, key, data, nil)
}

// PutIf writes it only while the document has the version (ErrConflict where it has another, ErrNotFound where there
// is none): the version of the document as the plugin read it.
func (s *StoreClient) PutIf(ctx context.Context, collection, key string, data any, version int64) (*Document, error) {
	return s.put(ctx, collection, key, data, http.Header{"If-Match": {strconv.Quote(strconv.FormatInt(version, 10))}})
}

// Create writes it only where there is no document at key yet (ErrConflict where there is one).
func (s *StoreClient) Create(ctx context.Context, collection, key string, data any) (*Document, error) {
	return s.put(ctx, collection, key, data, http.Header{"If-None-Match": {"*"}})
}

func (s *StoreClient) put(
	ctx context.Context, collection, key string, data any, header http.Header,
) (*Document, error) {
	body, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var doc Document
	if err := s.do(ctx, http.MethodPut, s.document(collection, key), header, body, &doc); err != nil {
		return nil, err
	}
	return &doc, nil
}

// Delete removes the document of the collection at key, where version is above 0 only while it has that version
// (ErrConflict where it has another); ErrNotFound where there is none.
func (s *StoreClient) Delete(ctx context.Context, collection, key string, version int64) error {
	var header http.Header
	if version > 0 {
		header = http.Header{"If-Match": {strconv.Quote(strconv.FormatInt(version, 10))}}
	}
	return s.do(ctx, http.MethodDelete, s.document(collection, key), header, nil, nil)
}

// Query asks the collection for the documents the query selects.
func (s *StoreClient) Query(ctx context.Context, collection string, query Query) (*QueryResult, error) {
	body, err := json.Marshal(query)
	if err != nil {
		return nil, err
	}
	var result QueryResult
	if err := s.do(ctx, http.MethodPost, PathQuery+url.PathEscape(collection), nil, body, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *StoreClient) document(collection, key string) string {
	return PathStore + url.PathEscape(collection) + "/" + url.PathEscape(key)
}

// do sends a request to the API of Camus and reads its answer into into (nil: none is read).
func (s *StoreClient) do(
	ctx context.Context, method, path string, header http.Header, body []byte, into any,
) error {
	req, err := http.NewRequestWithContext(ctx, method, s.base+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	for name, values := range header {
		req.Header[name] = values
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxCollection))
	if err != nil {
		return err
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case resp.StatusCode == http.StatusPreconditionFailed:
		return ErrConflict
	case resp.StatusCode >= 300:
		var failed ErrorBody
		if json.Unmarshal(data, &failed) == nil && failed.Error != "" {
			return fmt.Errorf("the store answered %d: %s", resp.StatusCode, failed.Error)
		}
		return fmt.Errorf("the store answered %d", resp.StatusCode)
	case into == nil || len(data) == 0:
		return nil
	}
	return json.Unmarshal(data, into)
}
