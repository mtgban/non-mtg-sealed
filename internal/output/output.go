// Package output writes outputs/<game>.json, the file datastore-gen and
// go-mtgban read.
package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

// Build is outputs/<game>.json: set, product name, then identifiers in file
// order, for every product holding a store id, sorted, and last what
// ignore.yaml settles. It fails on an id or identifier name the data files
// could not hold.
func Build(g *idfile.Game) ([]byte, error) {
	var sets []string
	for _, code := range slices.Sorted(maps.Keys(g.Sets)) {
		var lines []string
		for _, name := range slices.Sorted(maps.Keys(g.Sets[code])) {
			line, err := product(g.Sets[code][name].Identifiers)
			if err != nil {
				return nil, fmt.Errorf("product %q of set %q: %w", name, code, err)
			}
			if line != "" {
				lines = append(lines, "    "+quote(name)+": "+line)
			}
		}
		if len(lines) > 0 {
			sets = append(sets, "  "+quote(code)+": {\n"+strings.Join(lines, ",\n")+"\n  }")
		}
	}
	section, err := ignored(g)
	if err != nil {
		return nil, err
	}
	if section != "" {
		sets = append(sets, section)
	}
	if len(sets) == 0 {
		return []byte("{}\n"), nil
	}
	return []byte("{\n" + strings.Join(sets, ",\n") + "\n}\n"), nil
}

// product renders one product's identifiers as a JSON object on one line,
// or "" when it holds no store id.
func product(ids map[string]string) (string, error) {
	line, stores, err := fields(ids)
	if err != nil || stores == 0 {
		return "", err
	}
	return line, nil
}

// fields renders ids as a JSON object on one line, with how many store ids
// it holds; "" when it holds no identifier.
func fields(ids map[string]string) (string, int, error) {
	for idName := range ids {
		if !slices.Contains(idfile.IDNames, idName) {
			return "", 0, fmt.Errorf("unknown identifier %q", idName)
		}
	}
	var parts []string
	stores := 0
	for _, idName := range idfile.IDNames {
		id, ok := ids[idName]
		if !ok {
			continue
		}
		n, err := idfile.NormIdentifier(idName, id)
		if err != nil {
			return "", 0, err
		}
		if idName != idfile.TCGplayerID {
			stores++
		}
		parts = append(parts, quote(idName)+": "+quote(n))
	}
	if len(parts) == 0 {
		return "", 0, nil
	}
	return "{" + strings.Join(parts, ", ") + "}", stores, nil
}

// quote writes s as a JSON string, leaving <, > and & as they are.
func quote(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	// A string always encodes.
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}
