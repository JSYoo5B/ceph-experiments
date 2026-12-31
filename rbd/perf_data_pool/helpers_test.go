package perf_data_pool

import "testing"

func TestParseImageStats(t *testing.T) {
	const reply = `{"stat_descriptors": ["read_ops", "write_ops"], "pool_descriptors": {"2": "rbd-meta"}, "stats": [{"2/striped": [0, 1.5]}]}`
	if rows, err := parseImageStats([]byte(reply)); err != nil || !onlyWrites(rows, striped) || rows[0].Writes != 1.5 {
		t.Errorf("got %+v, %v", rows, err)
	}
	if rows, err := parseImageStats([]byte(`{"stat_descriptors": ["write_ops"], "pool_descriptors": {}, "stats": []}`)); err != nil || len(rows) != 0 {
		t.Errorf("no image: got %+v, %v", rows, err)
	}
	for _, document := range []string{
		"", "{}", `{"stat_descriptors": ["write_ops"], "stats": null}`, `{"stat_descriptors": [], "stats": []}`,
		`{"stat_descriptors": ["write_ops"], "stats": [{}]}`,
		`{"stat_descriptors": ["write_ops"], "pool_descriptors": {}, "stats": [{"2/striped": [1]}]}`,
		`{"stat_descriptors": ["write_ops"], "pool_descriptors": {"2": "rbd-meta"}, "stats": [{"2/striped": []}]}`,
	} {
		if rows, err := parseImageStats([]byte(document)); err == nil {
			t.Errorf("accepted %s as %+v", document, rows)
		}
	}
}

func TestReports(t *testing.T) {
	writes := func(i image, n float64) row { return row{i.Pool, i.Name, new(string), n} }
	both := []row{writes(striped, 1), writes(replicated, 2)}
	for name, c := range map[string]struct {
		reports
		want bool
	}{
		"both images":       {reports{Global: both, Control: both[1:]}, true},
		"no global image":   {reports{Global: both[1:], Control: both[1:]}, false},
		"no control":        {reports{Global: both}, false},
		"an idle control":   {reports{Global: both, Control: []row{writes(replicated, 0)}}, false},
		"another namespace": {reports{Global: both, Control: []row{{replicated.Pool, replicated.Name, nil, 2}}}, false},
		"two in the filter": {reports{Global: both, Control: both}, false},
	} {
		if got := c.controlsHold(); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}
