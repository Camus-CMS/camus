package analytics

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"math/bits"
	"slices"
)

// precision is the number of bits of a hash that choose a register of a Sketch: 2^12 registers, an error of about 1.6
// percent (1.04/√4096) for many visitors, and exact counts for a few (see Estimate).
const precision = 12

const registers = 1 << precision

// sparseMax is how many registers a sparse Sketch keeps before it keeps all of them: as many as take the room of all
// (4 bytes each in memory).
const sparseMax = registers / 4

// Sketch counts how many different hashes it was given, without keeping any of them: a HyperLogLog (Flajolet et al.,
// 2007). A hash chooses a register by its first bits and leaves there the position of the first 1 in the bits after
// them, if that is further than the one before; how far the registers got tells how many hashes there were, not which.
// Two sketches merge into the sketch of both (the visitors of two replicas of a day, or of the pages of a goal).
//
// While it saw few hashes, a sketch keeps only the registers they reached (sparse), and all of them once those would
// take more room: the visitors of a page that few people see cost a few bytes. The zero Sketch is empty.
type Sketch struct {
	dense  []uint8  // every register; nil while the sketch is sparse
	sparse []uint32 // the registers reached, by their index: index<<8 | rank
}

// Add counts a hash.
func (s *Sketch) Add(hash uint64) {
	index := uint32(hash >> (64 - precision))
	rest := hash<<precision | 1<<(precision-1)       // the 1 at the end keeps the rank within the bits there are
	s.set(index, uint8(bits.LeadingZeros64(rest))+1) //nolint:gosec // G115: at most 64 leading zeros
}

// set raises a register to rank.
func (s *Sketch) set(index uint32, rank uint8) {
	if s.dense != nil {
		s.dense[index] = max(s.dense[index], rank)
		return
	}
	i, found := slices.BinarySearchFunc(s.sparse, index, func(entry, index uint32) int {
		return cmp.Compare(entry>>8, index)
	})
	if found {
		s.sparse[i] = max(s.sparse[i], index<<8|uint32(rank))
		return
	}
	s.sparse = slices.Insert(s.sparse, i, index<<8|uint32(rank))
	if len(s.sparse) > sparseMax {
		s.densify()
	}
}

// densify keeps every register from now on.
func (s *Sketch) densify() {
	s.dense = make([]uint8, registers)
	for _, entry := range s.sparse {
		s.dense[entry>>8] = uint8(entry) //nolint:gosec // G115: the low byte of an entry is its rank
	}
	s.sparse = nil
}

// Merge adds what other counted.
func (s *Sketch) Merge(other *Sketch) {
	switch {
	case other == nil:
	case other.dense != nil:
		if s.dense == nil {
			s.densify()
		}
		for i, rank := range other.dense {
			s.dense[i] = max(s.dense[i], rank)
		}
	case s.dense != nil:
		for _, entry := range other.sparse {
			//nolint:gosec // G115: the low byte of an entry is its rank
			s.dense[entry>>8] = max(s.dense[entry>>8], uint8(entry))
		}
	case len(s.sparse) == 0:
		s.sparse = slices.Clone(other.sparse)
	default:
		s.sparse = mergeSparse(s.sparse, other.sparse)
		if len(s.sparse) > sparseMax {
			s.densify()
		}
	}
}

// mergeSparse merges two sparse lists of registers, the higher rank where both have one.
func mergeSparse(first, second []uint32) []uint32 {
	out := make([]uint32, 0, len(first)+len(second))
	for len(first) > 0 && len(second) > 0 {
		switch a, b := first[0]>>8, second[0]>>8; {
		case a < b:
			out, first = append(out, first[0]), first[1:]
		case b < a:
			out, second = append(out, second[0]), second[1:]
		default: // the same register: the entry of the higher rank is the greater
			out, first, second = append(out, max(first[0], second[0])), first[1:], second[1:]
		}
	}
	return append(append(out, first...), second...)
}

// Estimate is how many different hashes the sketch was given. While many registers are still empty it counts them
// (linear counting), which is exact for a few visitors and close for some hundreds.
func (s *Sketch) Estimate() int {
	if s == nil {
		return 0
	}
	const count = float64(registers)
	sum, empty := 0.0, 0
	if s.dense != nil {
		for _, rank := range s.dense {
			sum += math.Ldexp(1, -int(rank))
			if rank == 0 {
				empty++
			}
		}
	} else {
		empty = registers - len(s.sparse)
		sum = float64(empty)
		for _, entry := range s.sparse {
			sum += math.Ldexp(1, -int(uint8(entry))) //nolint:gosec // G115: the low byte of an entry is its rank
		}
	}
	if empty == registers {
		return 0
	}
	estimate := 0.7213 / (1 + 1.079/count) * count * count / sum
	if estimate <= 2.5*count && empty > 0 {
		estimate = count * math.Log(count/float64(empty))
	}
	return int(math.Round(estimate))
}

// MarshalJSON writes the registers in base64: all of them (registers bytes), or those reached, 3 bytes each (12 bits
// of the index, 6 of the rank; never registers bytes, which is no multiple of 3).
func (s *Sketch) MarshalJSON() ([]byte, error) {
	if s.dense != nil {
		return json.Marshal(base64.StdEncoding.EncodeToString(s.dense))
	}
	raw := make([]byte, 0, 3*len(s.sparse))
	for _, entry := range s.sparse {
		packed := entry>>8<<6 | entry&0x3f
		//nolint:gosec // G115: three bytes of the packed entry
		raw = append(raw, byte(packed>>16), byte(packed>>8), byte(packed))
	}
	return json.Marshal(base64.StdEncoding.EncodeToString(raw))
}

// errSketch is the error of a sketch that MarshalJSON did not write.
var errSketch = errors.New("a sketch of visitors has registers it cannot have")

// UnmarshalJSON reads what MarshalJSON wrote.
func (s *Sketch) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	raw, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return err
	}
	*s = Sketch{}
	if len(raw) == registers {
		s.dense = raw
		return nil
	}
	if len(raw)%3 != 0 || len(raw)/3 > sparseMax {
		return errSketch
	}
	s.sparse = make([]uint32, 0, len(raw)/3)
	for i := 0; i < len(raw); i += 3 {
		packed := uint32(raw[i])<<16 | uint32(raw[i+1])<<8 | uint32(raw[i+2])
		index, rank := packed>>6, packed&0x3f
		if index >= registers || rank == 0 || len(s.sparse) > 0 && index <= s.sparse[len(s.sparse)-1]>>8 {
			return errSketch
		}
		s.sparse = append(s.sparse, index<<8|rank)
	}
	return nil
}
