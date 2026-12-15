package datastore

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestReadMagic(t *testing.T) {
	doc := `{"meta":{"date":"x"},"data":{
	  "DSK":{"name":"Duskmourn","cards":[{"name":"A"}],"sealedProduct":[
	    {"name":"Duskmourn Booster Box","uuid":"u1","identifiers":{"tcgplayerProductId":"10","csiId":"5"}},
	    {"name":"Duskmourn Bundle","uuid":"u2"}]},
	  "LEA":{"name":"Alpha","cards":[]}}}`
	got, err := ReadMagic(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	want := []MagicProduct{
		{SetCode: "DSK", Name: "Duskmourn Booster Box", UUID: "u1", Identifiers: map[string]string{"tcgplayerProductId": "10", "csiId": "5"}},
		{SetCode: "DSK", Name: "Duskmourn Bundle", UUID: "u2"},
	}
	if !slices.EqualFunc(got, want, func(a, b MagicProduct) bool {
		return a.SetCode == b.SetCode && a.Name == b.Name && a.UUID == b.UUID && maps.Equal(a.Identifiers, b.Identifiers)
	}) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestReadMagicNullAndMissingData(t *testing.T) {
	got, err := ReadMagic(strings.NewReader(`{"data":null}`))
	if err != nil || len(got) != 0 {
		t.Errorf("null data: %v, %v", got, err)
	}
	if _, err := ReadMagic(strings.NewReader(`{"meta":{}}`)); err == nil {
		t.Error("no data: no error")
	}
	for _, doc := range []string{
		`{"data":{"A":{"sealedProduct":[{"name":"x"}]}}}`,
		`{"data":{"A":{"sealedProduct":[{"uuid":"u"}]}}}`,
		`{"data":[]}`,
		`{"data":{"A":{"sealedProduct":[`,
	} {
		if _, err := ReadMagic(strings.NewReader(doc)); err == nil {
			t.Errorf("%s: no error", doc)
		}
	}
}
