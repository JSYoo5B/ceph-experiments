package lifecycle_delete_marker_test

import "testing"

func TestInventory(t *testing.T) {
	marker := version{"held", "marker", true}
	held := version{"held", "data", false}
	current := version{"witness", "new", true}
	markers, data := []version{marker}, []version{held, current}
	if err := checkInventory(listing{Markers: markers, Data: []version{current, held}}, markers, data); err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]listing{
		"truncated":            {Truncated: true, Markers: markers, Data: data},
		"lost marker":          {Data: data},
		"eligible remains":     {Markers: []version{marker, {"alone", "extra", true}}, Data: data},
		"lost underlying data": {Markers: markers, Data: []version{current}},
		"old witness remains":  {Markers: markers, Data: []version{held, current, {"witness", "old", false}}},
		"wrong latest":         {Markers: markers, Data: []version{held, {"witness", "new", false}}},
		"wrong id":             {Markers: markers, Data: []version{held, {"witness", "old", true}}},
	} {
		if checkInventory(got, markers, data) == nil {
			t.Errorf("accepted %s", name)
		}
	}
}
