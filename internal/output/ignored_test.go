package output

import (
	"testing"

	"github.com/mtgban/non-mtg-sealed/internal/idfile"
)

func TestBuildIgnored(t *testing.T) {
	g := &idfile.Game{Ignore: []idfile.Ignored{
		{Store: "cardtraderId", ID: "7", Name: "Playmat", Reason: "accessory"},
		{Store: "mcmId", ID: "9", Name: `15" Tin`, Reason: "empty"},
		{Store: "mcmId", ID: "10", Name: "Box", Reason: "foreign"},
	}}
	want := `{
  "ignored": {
    "mcmId": {
      "9": "15\" Tin",
      "10": "Box"
    },
    "cardtraderId": {
      "7": "Playmat"
    }
  }
}
`
	got, err := Build(g)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("Build: got %s, want %s", got, want)
	}
	got, _, err = BuildMagic(g, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("BuildMagic: got %s, want %s", got, want)
	}
}
