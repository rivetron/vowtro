package connector

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// The website names every kind and says which were never tried. That list has to stay true.
func TestTheWebsiteNamesTheKinds(t *testing.T) {
	b, err := os.ReadFile("../../../site/src/data/stores.json")
	if os.IsNotExist(err) {
		t.Skip("the website is not here")
	}
	if err != nil {
		t.Fatal(err)
	}
	type group struct {
		Group          string
		Tried, Untried []string
	}
	var got, want []group
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	for _, k := range Kinds() {
		if k.Group == "Anything else" {
			continue
		}
		i := slices.IndexFunc(want, func(g group) bool { return g.Group == k.Group })
		if i < 0 {
			want, i = append(want, group{k.Group, []string{}, []string{}}), len(want)
		}
		if k.Untried {
			want[i].Untried = append(want[i].Untried, k.Name)
		} else {
			want[i].Tried = append(want[i].Tried, k.Name)
		}
	}
	a, _ := json.Marshal(got)
	c, _ := json.Marshal(want)
	if string(a) != string(c) {
		t.Errorf("site/src/data/stores.json is out of date; it should be\n%s", c)
	}
}
