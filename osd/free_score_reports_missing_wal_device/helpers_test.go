package free_score_reports_missing_wal_device

import "testing"

func TestParseReport(t *testing.T) {
	r := parseReport(0, "block:\n{\n    \"fragmentation_rating\": 0\n}\n\nbluefs-db:\n{}\n", "failure querying 'bluefs-wal'\n")
	if !r.has([]string{"block", "bluefs-db"}, []string{"bluefs-wal"}) || r.has([]string{"block", "bluefs-db"}, nil) {
		t.Errorf("got %+v", r)
	}
	if r := parseReport(0, "block:\n{}\n", ""); !r.has([]string{"block"}, nil) {
		t.Errorf("got %+v", r)
	}
	if r := parseReport(1, "", "error from cold_open: (2) No such file or directory\n"); r.Exit != 1 || r.Answered != nil || r.Failed != nil || r.has(nil, nil) {
		t.Errorf("got %+v", r)
	}
}
