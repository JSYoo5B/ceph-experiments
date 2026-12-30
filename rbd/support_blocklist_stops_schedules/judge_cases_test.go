package support_blocklist_stops_schedules_test

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestManagerAddresses(t *testing.T) {
	var m manager
	document := `{"active_gid":4,"active_clients":[{"addrvec":[{"type":"v2","addr":"10.0.0.1:0","nonce":7}]},{"name":"rbd_support","addrvec":[{"type":"v2","addr":"10.0.0.1:0","nonce":9}]}]}`
	if err := json.Unmarshal([]byte(document), &m); err != nil {
		t.Fatal(err)
	}
	if got := m.addresses(); m.ID != 4 || !slices.Equal(got, []string{"10.0.0.1:0/7", "10.0.0.1:0/9"}) {
		t.Errorf("%d, %v", m.ID, got)
	}
}

func TestLastMirror(t *testing.T) {
	var snapshots []snapshot
	document := `[{"id":3,"namespace":{"type":"mirror"}},{"id":5,"namespace":{"type":"mirror"}},{"id":8,"namespace":{"type":"user"}}]`
	if err := json.Unmarshal([]byte(document), &snapshots); err != nil {
		t.Fatal(err)
	}
	if got := lastMirror(snapshots); got != 5 {
		t.Errorf("got %d", got)
	}
	if got := lastMirror(nil); got != 0 {
		t.Errorf("got %d without snapshots", got)
	}
}

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		made                    int
		same                    bool
		reproduced, wantFailure bool
	}{
		"no snapshot":                    {0, true, true, false},
		"it goes on":                     {4, true, false, false},
		"only one":                       {1, true, false, true},
		"another manager":                {4, false, false, true},
		"no snapshot by another manager": {0, false, false, true},
	} {
		symptoms, err := judge(c.made, c.same)
		if (err != nil) != c.wantFailure || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
