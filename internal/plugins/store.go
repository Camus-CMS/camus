package plugins

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/plugin"
)

// The store of a plugin (see plugin.Store): the collections of documents its manifest names, which Camus keeps for it
// in the storage of the plugins, beside its notes and its events, a file per document:
// /<plugin>/store/<collection>/<the SHA-256 of its key>.json. A collection is read whole the first time it is used and
// then held in memory, where a query looks through it; a write writes the file of its document alone. That keeps the
// store as simple to run as the rest of plugin_data (a directory, a bucket), and bounds it (plugin.MaxDocuments,
// plugin.MaxCollection): what a plugin keeps of its work, not a database. The plugin reaches it through the API of
// Camus (see api.go), with the right plugin.RightStore. Without a storage the collections live in memory alone.

// store keeps the collections of one plugin, one change at a time.
type store struct {
	files resource.ReadWriter // nil: memory alone
	dir   string              // "/<plugin>/store"

	mu          sync.Mutex
	collections map[string]*collection // those read, by their names
}

// collection is a collection as it is held: its documents by their keys; indexes are those the values of the
// documents were taken for (see storedDocument.values), size the bytes of their data.
type collection struct {
	documents map[string]*storedDocument
	indexes   []string
	size      int
}

// storedDocument is a document as it is kept; values are the values of the indexes of the collection in its data
// (a text, a number or true or false), taken when it is read or written.
type storedDocument struct {
	Key     string          `json:"key"`
	Version int64           `json:"version"`
	Updated time.Time       `json:"updated"`
	Data    json.RawMessage `json:"data"`
	values  map[string]any
}

// Why a request to the store fails (see api.go for the answers).
var (
	errNoDocument     = errors.New("there is no document at the key")
	errPrecondition   = errors.New("the document is not as the write expected")
	errStoreFull      = errors.New("the collection is full")
	errBadQuery       = errors.New("the query cannot be answered")
	errBadDocument    = errors.New("the document cannot be kept")
	errNoCollection   = errors.New("the plugin has no such collection")
	collectionPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	indexPattern      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
)

func newStore(files resource.ReadWriter, name string) *store {
	return &store{files: files, dir: "/" + name + "/store", collections: map[string]*collection{}}
}

// checkStore checks the store a manifest names.
func checkStore(named *plugin.Store) error {
	if named == nil {
		return nil
	}
	if len(named.Collections) > plugin.MaxCollections {
		return fmt.Errorf("the store names more than %d collections", plugin.MaxCollections)
	}
	seen := map[string]bool{}
	for _, coll := range named.Collections {
		if !collectionPattern.MatchString(coll.Name) || seen[coll.Name] {
			return fmt.Errorf("the collection %q: no name of small letters, digits, _ and -, or one of another "+
				"collection", coll.Name)
		}
		seen[coll.Name] = true
		for _, index := range coll.Indexes {
			if !indexPattern.MatchString(index) {
				return fmt.Errorf("the collection %q: the index %q is no name of a field", coll.Name, index)
			}
		}
	}
	return nil
}

// condition is what a write expects of the document there: ifVersion above 0 that it has that version, ifAbsent that
// there is none.
type condition struct {
	ifVersion int64
	ifAbsent  bool
}

// get is the document at key of the collection named.
func (s *store) get(ctx context.Context, named plugin.Collection, key string) (plugin.Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	coll, err := s.read(ctx, named)
	if err != nil {
		return plugin.Document{}, err
	}
	doc, ok := coll.documents[key]
	if !ok {
		return plugin.Document{}, errNoDocument
	}
	return doc.public(key, true), nil
}

// put writes data, a JSON object, as the document at key, where the condition holds; created says it was not there.
func (s *store) put(
	ctx context.Context, named plugin.Collection, key string, data []byte, cond condition,
) (doc plugin.Document, created bool, err error) {
	if err := checkKey(key); err != nil {
		return plugin.Document{}, false, err
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, data); err != nil || !bytes.HasPrefix(compact.Bytes(), []byte("{")) {
		return plugin.Document{}, false, fmt.Errorf("%w: its data is no JSON object", errBadDocument)
	}
	if compact.Len() > plugin.MaxDocument {
		return plugin.Document{}, false, fmt.Errorf("%w: its data is larger than %d bytes", errBadDocument,
			plugin.MaxDocument)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	coll, err := s.read(ctx, named)
	if err != nil {
		return plugin.Document{}, false, err
	}
	before, there := coll.documents[key]
	switch {
	case cond.ifAbsent && there:
		return plugin.Document{}, false, errPrecondition
	case cond.ifVersion > 0 && !there:
		return plugin.Document{}, false, errNoDocument
	case cond.ifVersion > 0 && before.Version != cond.ifVersion:
		return plugin.Document{}, false, errPrecondition
	}
	size := coll.size + compact.Len()
	if there {
		size -= len(before.Data)
	} else if len(coll.documents) >= plugin.MaxDocuments {
		return plugin.Document{}, false, fmt.Errorf("%w: it holds %d documents", errStoreFull, plugin.MaxDocuments)
	}
	if size > plugin.MaxCollection {
		return plugin.Document{}, false, fmt.Errorf("%w: its documents would be larger than %d bytes", errStoreFull,
			plugin.MaxCollection)
	}
	stored := &storedDocument{Key: key, Version: 1, Updated: time.Now().UTC(), Data: compact.Bytes()}
	if there {
		stored.Version = before.Version + 1
	}
	if err := s.write(ctx, named.Name, stored); err != nil {
		return plugin.Document{}, false, err
	}
	stored.values = valuesOf(stored.Data, coll.indexes)
	coll.documents[key] = stored
	coll.size = size
	return stored.public(key, false), !there, nil
}

// remove removes the document at key, where it has the version ifVersion (above 0).
func (s *store) remove(ctx context.Context, named plugin.Collection, key string, ifVersion int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	coll, err := s.read(ctx, named)
	if err != nil {
		return err
	}
	before, there := coll.documents[key]
	switch {
	case !there:
		return errNoDocument
	case ifVersion > 0 && before.Version != ifVersion:
		return errPrecondition
	}
	if s.files != nil {
		if err := s.files.Delete(ctx, s.file(named.Name, key)); err != nil && !errors.Is(err, resource.ErrNotFound) {
			return err
		}
	}
	delete(coll.documents, key)
	coll.size -= len(before.Data)
	return nil
}

// maxQueryBytes is the most data an answer to a query carries: the documents after it come with the next request.
const maxQueryBytes = 4 << 20

// query answers a query of the collection named: the documents it selects, in its order, from its cursor on.
func (s *store) query(ctx context.Context, named plugin.Collection, asked plugin.Query) (plugin.QueryResult, error) {
	if err := checkQuery(named, asked); err != nil {
		return plugin.QueryResult{}, err
	}
	limit := asked.Limit
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, plugin.MaxQuery)
	field, descending := strings.CutPrefix(asked.Order, "-")
	if field == "" {
		descending = false
	}
	var after *position
	if asked.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(asked.Cursor)
		if err != nil || json.Unmarshal(raw, &after) != nil || after == nil {
			return plugin.QueryResult{}, fmt.Errorf("%w: the cursor is none of this store", errBadQuery)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	coll, err := s.read(ctx, named)
	if err != nil {
		return plugin.QueryResult{}, err
	}
	var found []position
	for key, doc := range coll.documents {
		if !strings.HasPrefix(key, asked.KeyPrefix) || !meets(doc.values, asked.Where) {
			continue
		}
		place := position{Key: key}
		if field != "" {
			place.Value, place.Has = doc.values[field], doc.values[field] != nil
		}
		found = append(found, place)
	}
	order := func(a, b position) int { return a.compare(b, descending) }
	slices.SortFunc(found, order)
	if after != nil {
		start, _ := slices.BinarySearchFunc(found, *after, order)
		if start < len(found) && order(found[start], *after) == 0 {
			start++
		}
		found = found[start:]
	}
	result := plugin.QueryResult{Documents: []plugin.Document{}}
	size := 0
	for i, place := range found {
		doc := coll.documents[place.Key]
		if i == limit || (i > 0 && size+len(doc.Data) > maxQueryBytes) {
			last, _ := json.Marshal(found[i-1])
			result.Cursor = base64.RawURLEncoding.EncodeToString(last)
			break
		}
		size += len(doc.Data)
		result.Documents = append(result.Documents, doc.public(place.Key, true))
	}
	return result, nil
}

// position is where a document stands in the order of a query: the value of the field it is ordered by (Has false
// where it has none), then its key. A cursor is the position of the last document of an answer.
type position struct {
	Value any    `json:"v,omitempty"`
	Has   bool   `json:"h,omitempty"`
	Key   string `json:"k"`
}

// compare orders two positions: by the value, highest first where descending, the documents without one last, then
// by the keys.
func (p position) compare(other position, descending bool) int {
	switch {
	case p.Has && !other.Has:
		return -1
	case !p.Has && other.Has:
		return 1
	case p.Has:
		if by := compareValues(p.Value, other.Value); by != 0 {
			if descending {
				return -by
			}
			return by
		}
	}
	return strings.Compare(p.Key, other.Key)
}

// compareValues orders two values of an index: false before true, numbers before texts, numbers by their size, texts
// by their bytes.
func compareValues(left, right any) int {
	rank := func(v any) int {
		switch v.(type) {
		case bool:
			return 0
		case float64:
			return 1
		}
		return 2
	}
	if by := cmp.Compare(rank(left), rank(right)); by != 0 {
		return by
	}
	switch typed := left.(type) {
	case bool:
		other, _ := right.(bool)
		switch {
		case typed == other:
			return 0
		case !typed:
			return -1
		}
		return 1
	case float64:
		other, _ := right.(float64)
		return cmp.Compare(typed, other)
	case string:
		other, _ := right.(string)
		return strings.Compare(typed, other)
	}
	return 0
}

// meets says whether the values of a document meet every condition.
func meets(values map[string]any, where []plugin.Condition) bool {
	for _, cond := range where {
		value, has := values[cond.Field]
		if !has {
			if cond.Op == plugin.OpNe {
				continue
			}
			return false
		}
		if !holds(value, cond) {
			return false
		}
	}
	return true
}

// holds says whether a value of a document meets a condition, of which checkQuery made sure it can be asked.
func holds(value any, cond plugin.Condition) bool {
	same := func(other any) bool { return kindOf(value) == kindOf(other) && compareValues(value, other) == 0 }
	switch cond.Op {
	case plugin.OpEq:
		return same(cond.Value)
	case plugin.OpNe:
		return !same(cond.Value)
	case plugin.OpIn:
		list, _ := cond.Value.([]any)
		return slices.ContainsFunc(list, same)
	case plugin.OpPrefix:
		text, ok := value.(string)
		prefix, _ := cond.Value.(string)
		return ok && strings.HasPrefix(text, prefix)
	}
	if kindOf(value) != kindOf(cond.Value) || kindOf(value) == "bool" {
		return false
	}
	by := compareValues(value, cond.Value)
	switch cond.Op {
	case plugin.OpLt:
		return by < 0
	case plugin.OpLte:
		return by <= 0
	case plugin.OpGt:
		return by > 0
	}
	return by >= 0 // plugin.OpGte
}

// kindOf is the kind of a value of an index: "bool", "number", "text", or "" for none of them.
func kindOf(value any) string {
	switch value.(type) {
	case bool:
		return "bool"
	case float64:
		return "number"
	case string:
		return "text"
	}
	return ""
}

// checkQuery refuses a query that names no index of the collection, an operator it does not know, or a value that is
// no text, number or true or false.
func checkQuery(named plugin.Collection, asked plugin.Query) error {
	if field := strings.TrimPrefix(asked.Order, "-"); field != "" && !slices.Contains(named.Indexes, field) {
		return fmt.Errorf("%w: it orders by %q, which is no index of the collection", errBadQuery, field)
	}
	for _, cond := range asked.Where {
		if !slices.Contains(named.Indexes, cond.Field) {
			return fmt.Errorf("%w: %q is no index of the collection", errBadQuery, cond.Field)
		}
		if !slices.Contains(plugin.Ops, cond.Op) {
			return fmt.Errorf("%w: the operator %q is none the store knows", errBadQuery, cond.Op)
		}
		values := []any{cond.Value}
		switch cond.Op {
		case plugin.OpIn:
			list, ok := cond.Value.([]any)
			if !ok {
				return fmt.Errorf("%w: %s %s takes a list", errBadQuery, cond.Field, cond.Op)
			}
			values = list
		case plugin.OpPrefix:
			if _, ok := cond.Value.(string); !ok {
				return fmt.Errorf("%w: %s %s takes a text", errBadQuery, cond.Field, cond.Op)
			}
		}
		for _, value := range values {
			if kindOf(value) == "" {
				return fmt.Errorf("%w: %s %s takes a text, a number or true or false", errBadQuery, cond.Field,
					cond.Op)
			}
		}
	}
	return nil
}

// checkKey refuses a key that is empty, too long, or holds what is no text.
func checkKey(key string) error {
	if key == "" || len(key) > plugin.MaxKey || !utf8.ValidString(key) ||
		strings.ContainsFunc(key, unicode.IsControl) {
		return fmt.Errorf("%w: its key is empty, longer than %d bytes, or no text", errBadDocument, plugin.MaxKey)
	}
	return nil
}

// valuesOf are the values of the indexes in the data of a document: those that are a text, a number or true or false.
func valuesOf(data json.RawMessage, indexes []string) map[string]any {
	if len(indexes) == 0 {
		return nil
	}
	var fields map[string]any
	if json.Unmarshal(data, &fields) != nil {
		return nil
	}
	values := map[string]any{}
	for _, index := range indexes {
		if value := fields[index]; kindOf(value) != "" {
			values[index] = value
		}
	}
	return values
}

// public is the document as the plugin gets it, with its data or without.
func (d *storedDocument) public(key string, withData bool) plugin.Document {
	out := plugin.Document{Key: key, Version: d.Version, Updated: d.Updated}
	if withData {
		out.Data = d.Data
	}
	return out
}

// read is the collection named, read once and held; the values of its indexes are taken anew where the manifest
// names others than they were taken for. The caller holds s.mu.
func (s *store) read(ctx context.Context, named plugin.Collection) (*collection, error) {
	coll, ok := s.collections[named.Name]
	if !ok {
		coll = &collection{documents: map[string]*storedDocument{}}
		if s.files != nil {
			if err := s.load(ctx, named.Name, coll); err != nil {
				return nil, err
			}
		}
		coll.indexes = []string{} // the values are taken below
		s.collections[named.Name] = coll
	}
	if !slices.Equal(coll.indexes, named.Indexes) {
		coll.indexes = slices.Clone(named.Indexes)
		for _, doc := range coll.documents {
			doc.values = valuesOf(doc.Data, coll.indexes)
		}
	}
	return coll, nil
}

// load reads the documents of the collection of that name from the storage into coll.
func (s *store) load(ctx context.Context, name string, coll *collection) error {
	dir := s.dir + "/" + name
	entries, err := s.files.List(ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir || !strings.HasSuffix(entry.Name, ".json") {
			continue
		}
		got, err := s.files.Get(ctx, dir+"/"+entry.Name)
		if errors.Is(err, resource.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		doc := &storedDocument{}
		if err := json.Unmarshal(got.Data, doc); err != nil || doc.Key == "" {
			return fmt.Errorf("%s/%s holds no document: %w", dir, entry.Name, err)
		}
		coll.documents[doc.Key] = doc
		coll.size += len(doc.Data)
	}
	return nil
}

// write writes the file of a document. The caller holds s.mu.
func (s *store) write(ctx context.Context, name string, doc *storedDocument) error {
	if s.files == nil {
		return nil
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return s.files.Put(ctx, s.file(name, doc.Key), data)
}

// file is the file of the document at key in the collection of that name: named after the SHA-256 of the key, which
// may hold what no name of a file may (a "/", or more bytes than a name takes).
func (s *store) file(name, key string) string {
	sum := sha256.Sum256([]byte(key))
	return s.dir + "/" + name + "/" + hex.EncodeToString(sum[:]) + ".json"
}
