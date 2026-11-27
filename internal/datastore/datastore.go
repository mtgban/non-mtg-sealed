// Package datastore reads the sealed products out of a published game
// datastore, the one place that knows what the document looks like.
package datastore

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"
)

// Games lists every game with a datastore, in the order used everywhere.
var Games = []string{"riftbound", "lorcana", "onepiece", "yugioh", "fleshandblood", "pokemon", "gundam", "palworld"}

// Product is one sealed product, identified by its TCGplayer product id.
type Product struct {
	TCGplayerID int
	Name        string
	SetCode     string
}

type entry struct {
	Name          string `json:"name"`
	SetCode       string `json:"setCode"`
	ExternalLinks struct {
		TCGplayerID int `json:"tcgPlayerId"`
	} `json:"externalLinks"`
}

type document struct {
	// Only the six plain games name their game inside data.
	Game   string  `json:"game"`
	Sealed []entry `json:"sealed"`
	// Riftbound keeps its sealed items in the card gallery's blades.
	PageProps *struct {
		Page struct {
			Blades []struct {
				Sealed struct {
					Items []entry `json:"items"`
				} `json:"sealed"`
			} `json:"blades"`
		} `json:"page"`
	} `json:"pageProps"`
}

// Read returns the sealed products of one game's datastore, sorted by
// TCGplayerID. The reader holds plain JSON (the caller decompresses).
// Riftbound's and Lorcana's documents name no game, so they are checked
// by shape: a document that names a game, or a Riftbound read without
// pageProps, is refused.
func Read(r io.Reader, game string) ([]Product, error) {
	if !slices.Contains(Games, game) {
		return nil, fmt.Errorf("unknown game %q, want one of %v", game, Games)
	}
	var env struct {
		Data *document `json:"data"`
	}
	if err := json.NewDecoder(r).Decode(&env); err != nil {
		return nil, fmt.Errorf("reading the %s datastore: %w", game, err)
	}
	if env.Data == nil {
		return nil, fmt.Errorf("the %s datastore has no data key", game)
	}
	doc := env.Data
	var entries []entry
	switch game {
	case "riftbound":
		if doc.Game != "" {
			return nil, fmt.Errorf("the datastore is for game %q, not %q", doc.Game, game)
		}
		if doc.PageProps == nil {
			return nil, fmt.Errorf("the %s datastore has no pageProps", game)
		}
		for _, blade := range doc.PageProps.Page.Blades {
			entries = append(entries, blade.Sealed.Items...)
		}
	case "lorcana":
		if doc.Game != "" {
			return nil, fmt.Errorf("the datastore is for game %q, not %q", doc.Game, game)
		}
		if doc.PageProps != nil {
			return nil, fmt.Errorf("the datastore has pageProps, it is not a %s datastore", game)
		}
		entries = doc.Sealed
	default:
		if doc.Game != game {
			return nil, fmt.Errorf("the datastore is for game %q, not %q", doc.Game, game)
		}
		entries = doc.Sealed
	}

	products := make([]Product, 0, len(entries))
	seen := map[int]string{}
	for _, e := range entries {
		id := e.ExternalLinks.TCGplayerID
		if id == 0 {
			return nil, fmt.Errorf("%s sealed product %q has no tcgPlayerId", game, e.Name)
		}
		if first, ok := seen[id]; ok {
			return nil, fmt.Errorf("%s sealed products %q and %q share tcgPlayerId %d", game, first, e.Name, id)
		}
		seen[id] = e.Name
		products = append(products, Product{TCGplayerID: id, Name: e.Name, SetCode: e.SetCode})
	}
	slices.SortFunc(products, func(a, b Product) int { return cmp.Compare(a.TCGplayerID, b.TCGplayerID) })
	return products, nil
}
