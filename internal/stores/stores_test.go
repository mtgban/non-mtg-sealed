package stores

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/mtgban/go-mtgban/matcher"
	"github.com/mtgban/go-mtgban/mtgban"

	"github.com/mtgban/non-mtg-sealed/internal/idfile"
	"github.com/mtgban/non-mtg-sealed/internal/propose"
)

func TestAllMatchesContract(t *testing.T) {
	want := map[string][]string{
		"mcmId":             {"lorcana", "riftbound", "onepiece", "pokemon", "yugioh", "fleshandblood", "gundam"},
		"cardtraderId":      {"lorcana", "riftbound", "onepiece", "pokemon", "yugioh", "fleshandblood", "gundam"},
		"csiId":             {"lorcana", "riftbound", "onepiece", "pokemon", "yugioh"},
		"scgId":             {"lorcana", "riftbound", "fleshandblood"},
		"miniaturemarketId": {"lorcana", "riftbound", "onepiece", "fleshandblood", "gundam"},
	}
	complete := map[string]bool{"mcmId": true, "cardtraderId": true, "scgId": true}
	names := make([]string, len(All))
	for i, s := range All {
		names[i] = s.IDName
		if !slices.Equal(s.Games, want[s.IDName]) {
			t.Errorf("%s games = %v, want %v", s.IDName, s.Games, want[s.IDName])
		}
		if s.Complete != complete[s.IDName] {
			t.Errorf("%s complete = %v, want %v", s.IDName, s.Complete, complete[s.IDName])
		}
		if s.Match == nil {
			t.Errorf("%s has no Match", s.IDName)
		}
	}
	byHand := []string{"gamenerdzId"}
	daily := slices.DeleteFunc(slices.Clone(idfile.Stores), func(name string) bool { return slices.Contains(byHand, name) })
	if !slices.Equal(names, daily) {
		t.Errorf("stores = %v, want %v", names, daily)
	}
}

// sealedIDs answers what the backend holds for a sealed product: its
// identifiers, nil when it has none or is not there.
func sealedIDs(t *testing.T, b *matcher.Backend, uuid string) map[string]string {
	t.Helper()
	co, err := b.GetUUID(uuid)
	if err != nil {
		t.Fatalf("%s: %v", uuid, err)
	}
	return co.Identifiers
}

// plainDoc is a pokemon datastore with one card and one sealed product that
// carries store ids beside its TCGplayer id, the card an identifiers object
// of its own.
const plainDoc = `{"meta":{"version":"1"},"data":{
"game":"pokemon",
"sets":{"SV1":{"name":"Scarlet & Violet","releaseDate":"2023-03-31"}},
"cards":[{"id":"sv1-1-holofoil","name":"Sprigatito","setCode":"SV1","number":"1","rarity":"Common","finish":"Holofoil",
  "externalLinks":{"tcgPlayerId":12345678901234567,"cardmarketId":700,"cardmarketIds":[9]},
  "identifiers":{"tcgdexId":"sv1-1","mcmId":"700","scgId":"x"}}],
"sealed":[{"id":"sv1-500","name":"Scarlet & Violet Elite Trainer Box","setCode":"SV1","image":"x",
  "externalLinks":{"tcgPlayerId":500},
  "identifiers":{"tcgplayerProductId":"500",` + `"mcmId":"7","cardtraderId":"501","csiId":"C1","scgId":"S1","miniaturemarketId":"M1"}}]}}`

const riftboundDoc = `{"meta":{"version":"1"},"data":{"pageProps":{"page":{"blades":[{"type":"other"},
{"type":"riftboundCardGallery","cards":{"items":[]},"sealed":{"items":[
 {"id":"unl-678150","name":"Unleashed - Booster Box","setCode":"UNL","externalLinks":{"tcgPlayerId":678150},"identifiers":{"mcmId":"1","csiId":"X 1","other":"keep"}}]}}]}}}}`

const lorcanaDoc = `{"meta":{"version":"1"},"data":{"sets":{"1":{"name":"The First Chapter"}},"cards":[],
"sealed":[{"id":"1-482407","name":"Booster \"Box\" \\ \u0001\t é <&>","flags":[true,false,null,-2.5e3],"setCode":"1","externalLinks":{"tcgPlayerId":482407},"identifiers":{"cardtraderId":"3","csiId":"L1","inner":{"identifiers":{"scgId":"deep","keep":1.50}}}}]}}`

func decode(t *testing.T, data []byte) any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decoding %s: %v", data, err)
	}
	return v
}

// equalJSON compares two decoded JSON values.
func equalJSON(a, b any) bool {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			w, ok := y[k]
			if !ok || !equalJSON(v, w) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		return ok && slices.EqualFunc(x, y, equalJSON)
	case json.Number:
		y, ok := b.(json.Number)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case nil:
		return b == nil
	}
	return false
}

// dropStoreKeys removes the five store keys from every identifiers object
// of a decoded document, the slow way.
func dropStoreKeys(v any, ids bool) {
	switch x := v.(type) {
	case map[string]any:
		if ids {
			for _, k := range idfile.Stores {
				delete(x, k)
			}
		}
		for k, child := range x {
			dropStoreKeys(child, k == "identifiers")
		}
	case []any:
		for _, child := range x {
			dropStoreKeys(child, false)
		}
	}
}

func TestWithoutStoreIDs(t *testing.T) {
	for name, doc := range map[string]string{"plain": plainDoc, "riftbound": riftboundDoc, "lorcana": lorcanaDoc} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			if err := WithoutStoreIDs(strings.NewReader(doc), &out); err != nil {
				t.Fatal(err)
			}
			for _, field := range idfile.Stores {
				if strings.Contains(out.String(), `"`+field+`"`) {
					t.Errorf("%s survived: %s", field, out.String())
				}
			}
			if !strings.Contains(out.String(), `"tcgPlayerId"`) {
				t.Errorf("tcgPlayerId dropped: %s", out.String())
			}
			want := decode(t, []byte(doc))
			dropStoreKeys(want, false)
			got := decode(t, out.Bytes())
			if !equalJSON(got, want) {
				t.Errorf("got %s\nwant %v", out.String(), want)
			}
		})
	}

	var out bytes.Buffer
	if err := WithoutStoreIDs(strings.NewReader(plainDoc), &out); err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{`"cardmarketId":700`, `"cardmarketIds":[9]`, "12345678901234567", `"tcgdexId":"sv1-1"`, `"tcgplayerProductId":"500"`} {
		if !strings.Contains(out.String(), kept) {
			t.Errorf("%s not kept: %s", kept, out.String())
		}
	}
	before, err := matcher.Open(matcher.GamePokemon, strings.NewReader(plainDoc))
	if err != nil {
		t.Fatal(err)
	}
	if got := sealedIDs(t, before, "sv1-500")["mcmId"]; got != "7" {
		t.Fatalf("unstripped mcmId = %q, want 7", got)
	}
	b, err := matcher.Open(matcher.GamePokemon, &out)
	if err != nil {
		t.Fatal(err)
	}
	got := sealedIDs(t, b, "sv1-500")
	if !maps.Equal(got, map[string]string{"tcgplayerProductId": "500"}) {
		t.Errorf("stripped identifiers = %v, want only the TCGplayer id", got)
	}
}

func TestWithoutStoreIDsKeepsOtherSpellings(t *testing.T) {
	// The strip reads keys exactly; the check after matcher.Open catches
	// the spellings encoding/json would still read.
	doc := `{"a":{"Identifiers":{"mcmId":"1"},"identifiers":{"MCMID":"2","mcmId":"3"}}}`
	var out bytes.Buffer
	if err := WithoutStoreIDs(strings.NewReader(doc), &out); err != nil {
		t.Fatal(err)
	}
	want := `{"a":{"Identifiers":{"mcmId":"1"},"identifiers":{"MCMID":"2"}}}`
	if out.String() != want {
		t.Errorf("got %s, want %s", out.String(), want)
	}
}

func TestWithoutStoreIDsNonObjects(t *testing.T) {
	doc := `{"identifiers":[{"mcmId":"1"}],"x":{"identifiers":"mcmId"},"y":{"identifiers":null},"z":{"identifiers":{}}}`
	var out bytes.Buffer
	if err := WithoutStoreIDs(strings.NewReader(doc), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != doc {
		t.Errorf("got %s, want it unchanged", out.String())
	}
}

func TestWithoutStoreIDsRefusesBadJSON(t *testing.T) {
	for _, doc := range []string{`{"data":`, `{"data":[1,}`, ``} {
		var out bytes.Buffer
		if err := WithoutStoreIDs(strings.NewReader(doc), &out); err == nil {
			t.Errorf("%q: no error", doc)
		}
	}
}

// failWriter refuses every write.
type failWriter struct{}

var errWrite = errors.New("the reader went away")

func (failWriter) Write([]byte) (int, error) { return 0, errWrite }

// endless reads as a JSON array that never closes.
type endless struct{ read int }

var errReadOn = errors.New("read past the write error")

func (e *endless) Read(p []byte) (int, error) {
	if e.read > 1<<20 {
		return 0, errReadOn
	}
	if e.read == 0 {
		p[0] = '['
		e.read++
		return 1, nil
	}
	n := 0
	for n+2 <= len(p) {
		p[n], p[n+1] = '1', ','
		n += 2
	}
	e.read += n
	return n, nil
}

func TestWithoutStoreIDsStopsOnWriteError(t *testing.T) {
	r := &endless{}
	err := WithoutStoreIDs(r, failWriter{})
	if !errors.Is(err, errWrite) {
		t.Fatalf("err = %v, want the write error", err)
	}
	if r.read > 1<<16 {
		t.Errorf("read %d bytes after the writer failed", r.read)
	}
}

// allIDs carries every store's id beside the TCGplayer id.
const allIDs = `"externalLinks":{"tcgPlayerId":600001},"identifiers":{"tcgplayerProductId":"600001","mcmId":"7","cardtraderId":"501","csiId":"C1","scgId":"S1","miniaturemarketId":"M1","gamenerdzId":"901"}`

// riftboundLoadable and lorcanaLoadable are the least each game's loader
// accepts: a set, a card and a sealed product.
const riftboundLoadable = `{"meta":{"version":"1"},"data":{"pageProps":{"page":{"blades":[{
"type":"riftboundCardGallery",
"sets":{"items":[{"id":"OGN","name":"Origins","baseSetSize":298}]},
"cards":{"items":[{"id":"ogn-001","name":"Fixture Card","number":"001","setCode":"OGN","rarity":{"value":{"id":"common"}},
  "externalLinks":{"tcgPlayerId":100001},"printings":[{"finish":"Normal","id":"ogn-001_nonfoil"}]}]},
"sealed":{"items":[{"id":"ogn-600001","name":"Origins Booster Box","setCode":"OGN","image":"x",` + allIDs + `}]}}]}}}}`

const lorcanaLoadable = `{"meta":{"version":"1"},"data":{
"sets":{"1":{"name":"The First Chapter","releaseDate":"2023-08-18","type":"expansion","number":1}},
"cards":[{"id":101,"fullName":"Fixture Mouse - Brave Tailor","name":"Fixture Mouse","setCode":"1","number":"1","rarity":"Common",
  "printings":[{"finish":"Normal","id":"101"}],"externalLinks":{"tcgPlayerId":100001}}],
"sealed":[{"id":"1-600001","name":"The First Chapter Booster Pack","setCode":"1","image":"x",` + allIDs + `}]}}`

func TestStrippedLoadersHoldNoStoreIDs(t *testing.T) {
	for name, c := range map[string]struct {
		game matcher.Game
		doc  string
		uuid string
	}{
		"riftbound": {matcher.GameRiftbound, riftboundLoadable, "ogn-600001"},
		"lorcana":   {matcher.GameLorcana, lorcanaLoadable, "1-600001"},
	} {
		t.Run(name, func(t *testing.T) {
			raw, err := matcher.Open(c.game, strings.NewReader(c.doc))
			if err != nil {
				t.Fatal(err)
			}
			unstripped := sealedIDs(t, raw, c.uuid)
			for _, store := range idfile.Stores {
				if unstripped[store] == "" {
					t.Fatalf("unstripped %s missing: %v", store, unstripped)
				}
			}
			var out bytes.Buffer
			if err := WithoutStoreIDs(strings.NewReader(c.doc), &out); err != nil {
				t.Fatal(err)
			}
			b, err := matcher.Open(c.game, &out)
			if err != nil {
				t.Fatal(err)
			}
			got := sealedIDs(t, b, c.uuid)
			if !maps.Equal(got, map[string]string{"tcgplayerProductId": "600001"}) {
				t.Errorf("stripped identifiers = %v, want only the TCGplayer id", got)
			}
		})
	}
}

func TestAnswers(t *testing.T) {
	b, err := matcher.Open(matcher.GamePokemon, strings.NewReader(plainDoc))
	if err != nil {
		t.Fatal(err)
	}
	b.AddSealed("sv1-five", "Five Box", "SV1", "x", map[string]string{"tcgplayerProductId": "05"})
	b.AddSealed("sv1-made", "Made Here", "SV1", "", map[string]string{"mcmId": "9"})
	matches := []mtgban.SealedMatch{
		{StoreID: "1", Name: "Five", UUID: "sv1-five", Via: mtgban.SealedByName},
		{StoreID: "2", Name: "Made", UUID: "sv1-made", Via: mtgban.SealedByBridge},
		{StoreID: "3", Name: "Nope", Via: mtgban.SealedRefused, Reason: "no match"},
		{StoreID: "4", Name: "Lost", UUID: "sv1-nowhere", Via: mtgban.SealedByName},
	}
	got := Answers(b, matches)
	want := []propose.Answer{
		{SealedMatch: matches[0], TCGplayerID: "5", ProductSet: "SV1", ProductName: "Five Box"},
		{SealedMatch: matches[1], ProductSet: "SV1", ProductName: "Made Here"},
		{SealedMatch: matches[2]},
		{SealedMatch: matches[3]},
	}
	if !slices.Equal(got, want) {
		t.Errorf("answers\n got %+v\nwant %+v", got, want)
	}
}

func TestMatchNeedsCredential(t *testing.T) {
	want := map[string]string{
		"mcmId":        "CARDTRADER_TOKEN_BEARER",
		"cardtraderId": "CARDTRADER_TOKEN_BEARER",
		"scgId":        "SCG_API_KEY",
	}
	empty := func(string) string { return "" }
	for _, s := range All {
		variable, ok := want[s.IDName]
		if !ok {
			continue
		}
		_, err := s.Match(context.Background(), nil, empty)
		if err == nil || !strings.Contains(err.Error(), variable) {
			t.Errorf("%s: err = %v, want one naming %s", s.IDName, err, variable)
		}
	}
}
