// Package datastore reads the sealed products out of a published game
// datastore, the one place that knows what the document looks like.
package datastore

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Games lists every game with a datastore, in the order used everywhere.
var Games = []string{"riftbound", "lorcana", "onepiece", "yugioh", "fleshandblood", "pokemon", "gundam", "palworld"}

// Product is one sealed product: the datastore's own id for it, its TCGplayer
// product id, 0 for a product our list created, and its name and set.
type Product struct {
	ID          string
	TCGplayerID int
	Name        string
	SetCode     string
}

type entry struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	SetCode       string `json:"setCode"`
	ExternalLinks struct {
		TCGplayerID int `json:"tcgPlayerId"`
	} `json:"externalLinks"`
	Identifiers struct {
		TCGplayerID string `json:"tcgplayerProductId"`
	} `json:"identifiers"`
}

// tcgplayerID is the entry's TCGplayer id as the matcher reads it: from
// identifiers, else from externalLinks. The two must agree when both are set.
func (e entry) tcgplayerID() (int, error) {
	links, ids := e.ExternalLinks.TCGplayerID, e.Identifiers.TCGplayerID
	if ids == "" {
		return links, nil
	}
	n, err := strconv.Atoi(ids)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("sealed product %q of set %q has identifiers.tcgplayerProductId %q, not a TCGplayer id", e.Name, e.SetCode, ids)
	}
	if links != 0 && links != n {
		return 0, fmt.Errorf("sealed product %q of set %q has externalLinks.tcgPlayerId %d but identifiers.tcgplayerProductId %q", e.Name, e.SetCode, links, ids)
	}
	return n, nil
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

// Read returns the sealed products of one game's plain JSON datastore,
// sorted by TCGplayerID, those with none last by set code and name.
// Riftbound's and Lorcana's documents name no game and are checked by shape.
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
		id, err := e.tcgplayerID()
		if err != nil {
			return nil, fmt.Errorf("the %s datastore: %w", game, err)
		}
		if id != 0 {
			if first, ok := seen[id]; ok {
				return nil, fmt.Errorf("%s sealed products %q and %q share tcgPlayerId %d", game, first, e.Name, id)
			}
			seen[id] = e.Name
		}
		products = append(products, Product{ID: e.ID, TCGplayerID: id, Name: e.Name, SetCode: e.SetCode})
	}
	// A product our list created has no TCGplayer id; those sort last.
	key := func(p Product) int {
		if p.TCGplayerID == 0 {
			return math.MaxInt
		}
		return p.TCGplayerID
	}
	slices.SortFunc(products, func(a, b Product) int {
		return cmp.Or(
			cmp.Compare(key(a), key(b)),
			strings.Compare(a.SetCode, b.SetCode),
			strings.Compare(a.Name, b.Name),
		)
	})
	return products, nil
}
