package render

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/filetext"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/search"
	"github.com/camus-cms/camus/internal/site"
)

// The files of a site that the search finds by their text (see package filetext): PDF, Word, PowerPoint and
// OpenDocument. Each is a document of its own (search.Document.Format), at its address in the site, with the title its
// metadata give it in its language (the field title of files of the kind document), else its name, and the text it
// holds. A file in the folder of a language is of that language; one outside them, in a site of several, is found in
// each (search.Document.AllLanguages). A file whose rights expire (expires) is not found from then on.
//
// Reading the text of a file takes a while (a PDF of a hundred pages a second or so), so the renderer remembers what
// it read, by the SHA-256 of the file (and, for the working tree, by its version), up to maxKnownText; a publish hands
// it the files of the release it builds on (KnowFiles), so that only the files that changed are read again, also
// after a restart.

// maxKnownText bounds the text of files the renderer remembers; the oldest goes first.
const maxKnownText = 64 << 20

// knownText is the text of a file that was read, and the SHA-256 of the file.
type knownText struct{ text, hash string }

// fileTexts remembers the text of the files that were read.
type fileTexts struct {
	mu    sync.Mutex
	texts map[string]knownText
	order []string // the keys, the oldest first
	size  int
}

func (k *fileTexts) get(key string) (knownText, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	known, ok := k.texts[key]
	return known, ok
}

func (k *fileTexts) put(key string, known knownText) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.texts[key]; ok {
		return
	}
	if k.texts == nil {
		k.texts = map[string]knownText{}
	}
	k.texts[key] = known
	k.order = append(k.order, key)
	k.size += len(known.text)
	for k.size > maxKnownText && len(k.order) > 1 {
		oldest := k.order[0]
		k.size -= len(k.texts[oldest].text)
		delete(k.texts, oldest)
		k.order = k.order[1:]
	}
}

// KnowFiles takes over the text of the files among documents read before (those of the release a publish builds on),
// so that Documents need not read them again (see search.Document.Hash).
func (r *Renderer) KnowFiles(docs []search.Document) {
	for _, doc := range docs {
		if doc.Format != "" && doc.Hash != "" {
			r.texts.put("sha256:"+doc.Hash, knownText{text: doc.Text, hash: doc.Hash})
		}
	}
}

// fileDocuments adds to docs what the search knows of the files below dir whose text it reads (see the top of this
// file); hidden files and folders ("_", ".") are left out, and files the server does not deliver (media.extensions).
func (r *Renderer) fileDocuments(
	ctx context.Context, src resource.Driver, contentSite *site.Site, dir string, docs *[]search.Document,
) error {
	entries, err := src.List(ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if strings.HasPrefix(entry.Name, "_") || strings.HasPrefix(entry.Name, ".") {
			continue
		}
		full := path.Join(dir, entry.Name)
		if entry.IsDir {
			if err := r.fileDocuments(ctx, src, contentSite, full, docs); err != nil {
				return err
			}
			continue
		}
		if format := filetext.Format(entry.Name); format != "" && r.media.Allowed(entry.Name) {
			*docs = append(*docs, r.fileDocument(ctx, src, contentSite, full, format))
		}
	}
	return nil
}

// fileDocument is what the search knows of a file of a site.
func (r *Renderer) fileDocument(
	ctx context.Context, src resource.Driver, contentSite *site.Site, full, format string,
) search.Document {
	address, _ := contentSite.Rel(full)
	lang := contentSite.LanguageOf(address)
	meta := FileMeta(ctx, src, full)
	title, _ := model.MetaIn(meta, lang)["title"].(string)
	if title == "" {
		title, _ = meta["title"].(string)
	}
	if title = strings.TrimSpace(title); title == "" {
		title = path.Base(full)
	}
	doc := search.Document{
		Path: full, URL: address, Lang: lang, Format: format, Title: title,
		AllLanguages: contentSite.Multilingual() && lang == contentSite.Language(),
	}
	if until, ok := model.Expiry(meta, contentSite.Location()); ok {
		doc.Until = until.Format(time.RFC3339)
	}
	doc.Text, doc.Hash = r.fileText(ctx, src, full, format)
	return doc
}

// hashed is a store that knows the SHA-256 of its files without reading them (a release, see publish.ReleaseDriver).
type hashed interface {
	Hash(ctx context.Context, resourcePath string) (string, error)
}

// fileText returns the text of a file and its SHA-256: what was read before of the same file (by its hash, where the
// store knows it, else by its version), or read now. A file too large or not to be read has no text.
func (r *Renderer) fileText(ctx context.Context, src resource.Driver, full, format string) (text, hash string) {
	var keys []string
	switch store := src.(type) {
	case hashed:
		if sum, err := store.Hash(ctx, full); err == nil {
			keys = append(keys, "sha256:"+sum)
		}
	case resource.ContentHasher:
		if sum, known, err := store.ContentHash(ctx, full); err == nil && known {
			keys = append(keys, "sha256:"+sum)
		}
	}
	if versioned, ok := src.(resource.Versioned); ok && len(keys) == 0 {
		if version, err := versioned.Version(ctx, full); err == nil && version != "" {
			keys = append(keys, "version:"+full+"@"+version)
		}
	}
	for _, key := range keys {
		if known, ok := r.texts.get(key); ok {
			return known.text, known.hash
		}
	}
	if stat, err := resource.StatOf(ctx, src, full); err != nil || stat.Size > filetext.MaxSize {
		return "", ""
	}
	loaded, err := src.Get(ctx, full)
	if err != nil {
		return "", ""
	}
	sum := sha256.Sum256(loaded.Data)
	hash = hex.EncodeToString(sum[:])
	known, ok := r.texts.get("sha256:" + hash)
	if !ok {
		text, err := filetext.Read(format, loaded.Data)
		if err != nil {
			slog.Warn("the search cannot read the text of a file", "path", full, "err", err)
		}
		known = knownText{text: text, hash: hash}
		r.texts.put("sha256:"+hash, known)
	}
	for _, key := range keys {
		r.texts.put(key, known)
	}
	return known.text, known.hash
}
