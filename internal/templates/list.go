// Package templates keeps the templates a server offers: containers ready to
// be made (template: postgres). The official ones are not part of the
// program: they come in one list, signed with the key releases are signed
// with, downloaded and kept up to date. An administrator's own are files in
// a folder of the server, and one of them wins over an official one of the
// same name.
package templates

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"aead.dev/minisign"
)

// ListFile is the list's file: four lines of minisign signature, then the
// JSON they sign. One file, so a server never sees one without the other.
const ListFile = "templates.signed"

const maxList = 4 << 20

// List is the official templates.
type List struct {
	// Serial grows with every change; a server never goes back to an older list.
	Serial int `json:"serial"`
	// Templates holds each file by its name (postgres).
	Templates map[string]string `json:"templates"`
}

// comment ties a signature to a list: one made for a release, or for another
// list, is not taken for this one's.
func comment(serial int) string { return fmt.Sprintf("capibox templates %d", serial) }

// Sign writes the list and its signature as one file.
func (l List) Sign(key minisign.PrivateKey) ([]byte, error) {
	body, err := json.Marshal(l)
	if err != nil {
		return nil, err
	}
	sig := minisign.SignWithComments(key, body, comment(l.Serial), "signature of capibox's templates")
	return append(append(bytes.TrimRight(sig, "\n"), '\n'), body...), nil
}

// Open reads a list and checks that key signed it.
func Open(key minisign.PublicKey, data []byte) (List, error) {
	end := 0
	for range 4 {
		n := bytes.IndexByte(data[end:], '\n')
		if n < 0 {
			return List{}, errors.New("this is not a list of templates")
		}
		end += n + 1
	}
	sig, body := data[:end], data[end:]
	if !minisign.Verify(key, body, sig) {
		return List{}, errors.New("the list of templates is not signed with the key this server trusts")
	}
	var l List
	if err := json.Unmarshal(body, &l); err != nil {
		return List{}, fmt.Errorf("the list of templates: %w", err)
	}
	var s minisign.Signature
	if err := s.UnmarshalText(sig); err != nil {
		return List{}, err
	}
	if s.TrustedComment != comment(l.Serial) {
		return List{}, errors.New("the signature belongs to something else (" + s.TrustedComment + ")")
	}
	return l, nil
}

// Digest tells one set of templates from another.
func Digest(files map[string]string) string {
	h := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(h, "%s %d\n%s", name, len(files[name]), files[name])
	}
	return hex.EncodeToString(h.Sum(nil))
}
