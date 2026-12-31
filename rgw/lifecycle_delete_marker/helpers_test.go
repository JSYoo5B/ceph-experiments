package lifecycle_delete_marker

import "testing"

func TestCheckListing(t *testing.T) {
	marker := version{"held", "marker", true}
	held := version{"held", "data", false}
	current := version{"witness", "new", true}
	m, v := markers{marker}, versions{held, current}
	if err := checkListing(listing{Markers: m, Versions: versions{current, held}}, m, v); err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]listing{
		"truncated":            {Truncated: true, Markers: m, Versions: v},
		"lost marker":          {Versions: v},
		"eligible remains":     {Markers: markers{marker, {"alone", "extra", true}}, Versions: v},
		"lost underlying data": {Markers: m, Versions: versions{current}},
		"old witness remains":  {Markers: m, Versions: versions{held, current, {"witness", "old", false}}},
		"wrong latest":         {Markers: m, Versions: versions{held, {"witness", "new", false}}},
		"wrong id":             {Markers: m, Versions: versions{held, {"witness", "old", true}}},
	} {
		if checkListing(got, m, v) == nil {
			t.Errorf("accepted %s", name)
		}
	}
}
