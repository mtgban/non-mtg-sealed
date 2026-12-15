package datastore

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// MagicProduct is one sealed product of an AllPrintings set.
type MagicProduct struct {
	SetCode, Name, UUID string
	Identifiers         map[string]string
}

type magicSet struct {
	SealedProduct []struct {
		Name        string            `json:"name"`
		UUID        string            `json:"uuid"`
		Identifiers map[string]string `json:"identifiers"`
	} `json:"sealedProduct"`
}

// ReadMagic returns the sealed products of an AllPrintings document, set by
// set in document order. It streams data one set at a time, so the whole
// document is never held. It fails on a document with no data and on a
// product with no uuid or name.
func ReadMagic(r io.Reader) ([]MagicProduct, error) {
	dec := json.NewDecoder(r)
	if err := expectDelim(dec, '{'); err != nil {
		return nil, err
	}
	var out []MagicProduct
	found := false
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if key != "data" {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return nil, err
			}
			continue
		}
		found = true
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if tok == nil {
			continue
		}
		if d, ok := tok.(json.Delim); !ok || d != '{' {
			return nil, errors.New("data is not an object")
		}
		for dec.More() {
			code, err := dec.Token()
			if err != nil {
				return nil, err
			}
			var set magicSet
			if err := dec.Decode(&set); err != nil {
				return nil, fmt.Errorf("set %v: %w", code, err)
			}
			for _, p := range set.SealedProduct {
				if p.UUID == "" || p.Name == "" {
					return nil, fmt.Errorf("set %v has a sealed product with no uuid or no name (%q, %q)", code, p.UUID, p.Name)
				}
				out = append(out, MagicProduct{SetCode: code.(string), Name: p.Name, UUID: p.UUID, Identifiers: p.Identifiers})
			}
		}
		if err := expectDelim(dec, '}'); err != nil {
			return nil, err
		}
	}
	if !found {
		return nil, errors.New("the document has no data")
	}
	return out, nil
}

func expectDelim(dec *json.Decoder, want json.Delim) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); !ok || d != want {
		return fmt.Errorf("want %q, got %v", want, tok)
	}
	return nil
}
