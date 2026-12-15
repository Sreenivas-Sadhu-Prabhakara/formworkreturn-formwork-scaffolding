package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
)

// PhotoStore keeps the photographs taken at issue — the condition of the
// material as it left the yard — as plain files in one directory beside the
// data file.
//
// They are the evidence behind any later damage claim, so they are kept, and
// they are SENSITIVE: they are pictures of a customer's site. The directory is
// created owner-only (0700), every file is owner-only (0600), and the names
// are random hex with no item, site, contractor or date in them, so nothing
// about a customer leaks through a filename, a log line or a directory listing.
//
// Nothing is ever uploaded anywhere. The tool makes no outbound network call
// of any kind; the photos are served back only to the local interface, from
// the loopback address, by this process.
type PhotoStore struct {
	dir string
}

// photoName is the only shape this store will read or write.
var photoName = regexp.MustCompile(`^[0-9a-f]{32}\.(png|jpg|webp)$`)

// MaxPhotoBytes caps one photograph. A phone photo of a stack of props is well
// inside eight megabytes, and the cap stops a mistake filling the disk.
const MaxPhotoBytes = 8 << 20

// OpenPhotoStore points the store at <data-file>-photos/. The directory is not
// created until the first photograph is saved.
func OpenPhotoStore(dataPath string) *PhotoStore {
	base := dataPath
	if ext := filepath.Ext(base); ext != "" {
		base = base[:len(base)-len(ext)]
	}
	return &PhotoStore{dir: base + "-photos"}
}

// Dir is the directory, printed at startup and shown in the interface so the
// dealer knows exactly which folder to back up and who can read it.
func (p *PhotoStore) Dir() string { return p.dir }

// Save writes one photograph and returns its ID. The content type is sniffed
// from the bytes rather than trusted from the request, so a file that is not
// an image is refused whatever it was labelled.
func (p *PhotoStore) Save(raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", errors.New("that photograph is empty")
	}
	if len(raw) > MaxPhotoBytes {
		return "", fmt.Errorf("that photograph is %d bytes, over the %d-byte limit; take it at a smaller size", len(raw), MaxPhotoBytes)
	}
	var ext string
	switch http.DetectContentType(raw) {
	case "image/png":
		ext = "png"
	case "image/jpeg":
		ext = "jpg"
	case "image/webp":
		ext = "webp"
	default:
		return "", errors.New("that file is not a PNG, JPEG or WebP image")
	}

	if err := os.MkdirAll(p.dir, 0o700); err != nil {
		return "", fmt.Errorf("could not create the photo folder %s: %w", p.dir, err)
	}
	var key [16]byte
	if _, err := rand.Read(key[:]); err != nil {
		return "", fmt.Errorf("could not name the photograph: %w", err)
	}
	id := hex.EncodeToString(key[:]) + "." + ext
	if err := os.WriteFile(filepath.Join(p.dir, id), raw, 0o600); err != nil {
		return "", fmt.Errorf("could not save the photograph: %w", err)
	}
	return id, nil
}

// Open reads one photograph back by ID. The ID is matched against the shape
// this store produces before it touches the file system, so nothing that is
// not a name this tool generated — a path, a traversal, a link — can be asked
// for.
func (p *PhotoStore) Open(id string) ([]byte, string, error) {
	if !photoName.MatchString(id) {
		return nil, "", errors.New("that is not a photograph this tool stored")
	}
	raw, err := os.ReadFile(filepath.Join(p.dir, id))
	if err != nil {
		return nil, "", fmt.Errorf("that photograph is not in %s", p.dir)
	}
	switch filepath.Ext(id) {
	case ".png":
		return raw, "image/png", nil
	case ".webp":
		return raw, "image/webp", nil
	default:
		return raw, "image/jpeg", nil
	}
}
