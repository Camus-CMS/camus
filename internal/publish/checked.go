package publish

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"sync"
)

// checked remembers the blobs whose content was checked against their name before they were streamed (see
// FSStore.OpenBlob and BucketStore.OpenBlob), with the state of the file or object that was checked: a blob is read
// whole once for each state, not for every range a video player asks for.
type checked struct {
	mu    sync.Mutex
	state map[string]string // hash → the state checked
}

// maxChecked bounds what checked remembers; beyond, it begins anew.
const maxChecked = 1 << 16

// is reports whether the blob was checked in that state.
func (c *checked) is(hash, state string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return state != "" && c.state[hash] == state
}

// note remembers that the blob was checked in that state; nothing for an unknown state ("").
func (c *checked) note(hash, state string) {
	if state == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == nil || len(c.state) >= maxChecked {
		c.state = map[string]string{}
	}
	c.state[hash] = state
}

// checkStream reads content to its end, compares its hash with hash, and seeks back to its start.
func checkStream(hash string, content io.ReadSeeker) error {
	hasher := sha256.New()
	if _, err := io.Copy(hasher, content); err != nil {
		return err
	}
	if hex.EncodeToString(hasher.Sum(nil)) != hash {
		return fmt.Errorf("blob %s is corrupt (hash mismatch)", hash)
	}
	_, err := content.Seek(0, io.SeekStart)
	return err
}
