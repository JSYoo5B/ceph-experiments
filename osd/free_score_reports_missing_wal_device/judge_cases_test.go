package free_score_reports_missing_wal_device_test

import (
	"slices"
	"testing"
)

func TestParse(t *testing.T) {
	o := parse(0, "block:\n{\n    \"fragmentation_rating\": 0\n}\n\nbluefs-db:\n{}\n", "failure querying 'bluefs-wal'2026-01-01T00:00:00 -1 asok(0x1) AdminSocket: request not defined\n\n")
	if o.Exit != 0 || !slices.Equal(o.Answered, []string{block, db}) || !slices.Equal(o.Failed, []string{wal}) {
		t.Errorf("got %+v", o)
	}
	if o := parse(1, "", "error from cold_open: (2) No such file or directory\n"); o.Exit != 1 || o.Answered != nil || o.Failed != nil {
		t.Errorf("got %+v", o)
	}
}

func TestJudge(t *testing.T) {
	stores := func(first, second observation) []store {
		return []store{
			{[]string{block}, []string{db, wal}, map[string]observation{"free-score": first}},
			{[]string{block, db}, []string{wal}, map[string]observation{"free-score": second}},
		}
	}
	bad1, bad2 := observation{0, []string{block}, []string{db, wal}}, observation{0, []string{block, db}, []string{wal}}
	good1, good2 := observation{0, []string{block}, nil}, observation{0, []string{block, db}, nil}
	for name, c := range map[string]struct {
		stores                []store
		reproduced, wantError bool
	}{
		"failures":            {stores(bad1, bad2), true, false},
		"answers only":        {stores(good1, good2), false, false},
		"failures of one":     {stores(bad1, good2), false, true},
		"no answer":           {stores(good1, observation{0, nil, []string{wal}}), false, true},
		"another exit status": {stores(good1, observation{1, []string{block, db}, nil}), false, true},
		"nothing asked":       {nil, false, true},
	} {
		symptoms, err := judge(c.stores)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
