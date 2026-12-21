package media

import (
	"image"
	"sync"
	"sync/atomic"
	"time"
)

// The originals decoded for the variants made of them (see Variants.generate). A publish makes the variants of an
// image one after another, a dozen to a hundred of them (widths, formats, crops), and decoding the original anew for
// each took longer than many a conversion and allocated more than anything but the encoders: a photo of 12 megapixels
// takes 18 MB decoded, a poster of 11 megapixels 45 MB. So the last few originals stay decoded while variants are made
// of them, and are let go once none was asked for a short while.

// decodedIdle is how long a decoded original stays after its last use.
const decodedIdle = 10 * time.Second

// decodedOriginal is an original that is decoded, or being decoded.
type decodedOriginal struct {
	ready chan struct{} // closed once img and err are set
	img   image.Image
	err   error
	used  time.Time // guarded by decodedOriginals.mu
}

// decodedOriginals keeps the last originals decoded, by file and version, as many as conversions run at the same time.
type decodedOriginals struct {
	max  int
	idle time.Duration

	mu      sync.Mutex
	entries map[string]*decodedOriginal
	sweep   *time.Timer // lets go of the originals not used for idle; nil while none is kept

	decodes atomic.Int64 // how many originals were decoded (tests)
}

func newDecodedOriginals(maxEntries int, idle time.Duration) *decodedOriginals {
	return &decodedOriginals{max: max(1, maxEntries), idle: idle, entries: map[string]*decodedOriginal{}}
}

// get returns the original of fileKey (path|version) decoded: the one kept, the one another conversion decodes right
// now, or what decode returns, which is kept for the conversions after it. Without a key (a file without a version) it
// is decoded each time. An error is not kept: the next conversion tries again.
func (d *decodedOriginals) get(fileKey string, decode func() (image.Image, error)) (image.Image, error) {
	if fileKey == "" {
		d.decodes.Add(1)
		return decode()
	}
	now := time.Now()
	d.mu.Lock()
	if entry, ok := d.entries[fileKey]; ok {
		entry.used = now
		d.mu.Unlock()
		<-entry.ready
		return entry.img, entry.err
	}
	entry := &decodedOriginal{ready: make(chan struct{}), used: now}
	d.entries[fileKey] = entry
	d.evict()
	if d.sweep == nil {
		d.sweep = time.AfterFunc(d.idle, d.letGo)
	}
	d.mu.Unlock()

	d.decodes.Add(1)
	entry.img, entry.err = decode()
	close(entry.ready)
	if entry.err != nil {
		d.mu.Lock()
		if d.entries[fileKey] == entry {
			delete(d.entries, fileKey)
		}
		d.mu.Unlock()
	}
	return entry.img, entry.err
}

// evict lets go of the originals used longest ago, beyond max, of those decoded: one still being decoded stays, the
// conversions that wait for it hold it anyway. d.mu is held.
func (d *decodedOriginals) evict() {
	for len(d.entries) > d.max {
		oldestKey := ""
		var oldest *decodedOriginal
		for key, entry := range d.entries {
			select {
			case <-entry.ready:
			default:
				continue
			}
			if oldest == nil || entry.used.Before(oldest.used) {
				oldestKey, oldest = key, entry
			}
		}
		if oldest == nil {
			return
		}
		delete(d.entries, oldestKey)
	}
}

// letGo lets go of the originals not used for idle, and looks again while some are kept.
func (d *decodedOriginals) letGo() {
	d.mu.Lock()
	defer d.mu.Unlock()
	cutoff := time.Now().Add(-d.idle)
	for key, entry := range d.entries {
		select {
		case <-entry.ready:
			if entry.used.Before(cutoff) {
				delete(d.entries, key)
			}
		default:
		}
	}
	if len(d.entries) == 0 {
		d.sweep = nil
		return
	}
	d.sweep = time.AfterFunc(d.idle, d.letGo)
}

// kept is how many originals are kept decoded (tests).
func (d *decodedOriginals) kept() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.entries)
}
