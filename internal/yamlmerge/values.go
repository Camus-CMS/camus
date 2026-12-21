package yamlmerge

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
)

// What Merge and Lost look at, they look at in steps that grow with the size of the documents, not with its square or
// its depth: a mapping of 20,000 keys took 18 seconds, a draft nested 4000 deep (19 KB) 18 seconds and 24 GB, while the
// editorial server held the lock every save waits for.

// maxMergeDepth bounds how deep Merge and Lost go into the mappings and lists inside each other: deeper, a value counts
// as one, as a value both sides changed does (a conflict where they changed it in different ways). Content nests a
// dozen levels.
const maxMergeDepth = 64

// depthOf is how deep inside the document the value at a path lies: every segment begins with "/", and a slash in a
// key is escaped (see escape).
func depthOf(path string) int { return strings.Count(path, "/") }

// sameness compares values as data (see same), each mapping and each list summed up once: its digest is made of the
// digests of what it holds. Two values whose digests differ are not the same; two whose digests agree are compared
// whole, and neither Merge nor Lost goes deeper into them. Compared whole at every level, a value was compared as
// often as it lay deep.
type sameness struct {
	digests map[node][sha256.Size]byte
}

// node names a mapping or a list of the documents by its first item and its length. The key holds the items, so no
// other value takes their place in memory while the digests are kept.
type node struct {
	first any // *yaml.MapItem or *any
	size  int
}

func newSameness() *sameness { return &sameness{digests: map[node][sha256.Size]byte{}} }

// same says whether two values are the same as data, as the function same does.
func (s *sameness) same(a, b Value) bool {
	if a.Exists != b.Exists {
		return false
	}
	return !a.Exists || s.digest(a.Data) == s.digest(b.Data) && same(a, b)
}

// digest sums up a value as plain reads it: a mapping by its keys as text, in sorted order (the last of a key counts,
// as in plain), and what each holds; a list by what it holds, in its order; a text, a number or a flag by its value.
// Values of any other kind are summed up by their kind alone, and compared whole.
func (s *sameness) digest(value any) [sha256.Size]byte {
	var key node
	switch data := value.(type) {
	case yaml.MapSlice:
		if len(data) > 0 {
			key = node{&data[0], len(data)}
		}
	case []any:
		if len(data) > 0 {
			key = node{&data[0], len(data)}
		}
	}
	if key.first != nil {
		if sum, ok := s.digests[key]; ok {
			return sum
		}
	}
	summing := sha256.New()
	switch data := value.(type) {
	case yaml.MapSlice:
		held := make(map[string][sha256.Size]byte, len(data))
		for _, item := range data {
			held[fmt.Sprint(item.Key)] = s.digest(item.Value)
		}
		summing.Write([]byte{'m'})
		for _, name := range slices.Sorted(maps.Keys(held)) {
			writeText(summing, name)
			sum := held[name]
			summing.Write(sum[:])
		}
	case []any:
		summing.Write([]byte{'l'})
		for _, item := range data {
			sum := s.digest(item)
			summing.Write(sum[:])
		}
	default:
		switch scalar := plain(value).(type) {
		case string:
			summing.Write([]byte{'s'})
			writeText(summing, scalar)
		case number:
			summing.Write([]byte{'n'})
			writeText(summing, string(scalar))
		case bool:
			summing.Write([]byte{'b'})
			writeText(summing, strconv.FormatBool(scalar))
		default:
			summing.Write([]byte{'o'})
			writeText(summing, fmt.Sprintf("%T", scalar))
		}
	}
	var sum [sha256.Size]byte
	summing.Sum(sum[:0])
	if key.first != nil {
		s.digests[key] = sum
	}
	return sum
}

// writeText writes a text into a digest with its length before it, so that no two texts in a row sum up alike.
func writeText(summing hash.Hash, text string) {
	summing.Write(binary.AppendUvarint(nil, uint64(len(text))))
	summing.Write([]byte(text))
}

// keyed is a mapping by the names of its keys, the first of a name as entry finds it: looking up each key of a mapping
// in another one took steps that grow with the square of their size.
type keyed map[string]any

func keyedOf(mapping yaml.MapSlice) keyed {
	out := make(keyed, len(mapping))
	for _, item := range mapping {
		name := fmt.Sprint(item.Key)
		if _, ok := out[name]; !ok {
			out[name] = item.Value
		}
	}
	return out
}

// entry is the value of a key, as entry finds it in the mapping.
func (k keyed) entry(name string) Value {
	if value, ok := k[name]; ok {
		return Of(value)
	}
	return Value{}
}

// children looks up the parts of a value by the segments of a path (see Segments), with the value read once: a key of
// a mapping, an entry of a list by its id ("id=…") or by its index. Looked up part by part, the value was read again
// for each.
func children(value Value) func(segment string) Value {
	switch data := value.Data.(type) {
	case yaml.MapSlice:
		if value.Exists {
			byName := keyedOf(data)
			return func(segment string) Value { return byName.entry(unescape(segment)) }
		}
	case []any:
		if value.Exists {
			_, byID, withIDs := ids(data)
			return func(segment string) Value {
				if id, ok := strings.CutPrefix(segment, "id="); ok {
					if withIDs {
						return lookup(byID, unescape(id))
					}
					return Value{}
				}
				if k, err := strconv.Atoi(segment); err == nil && k >= 0 && k < len(data) {
					return Of(data[k])
				}
				return Value{}
			}
		}
	}
	return func(string) Value { return Value{} }
}
