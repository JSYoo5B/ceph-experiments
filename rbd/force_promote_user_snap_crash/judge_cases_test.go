package force_promote_user_snap_crash_test

import (
	"encoding/json"
	"testing"
)

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		promotion
		symptom, failure bool
	}{
		"an invalid address":       {promotion{139, false, false}, true, false},
		"an uncaught exception":    {promotion{134, false, false}, true, false},
		"the image is primary":     {promoted, false, false},
		"rbd refuses":              {promotion{22, false, false}, false, true},
		"the image has other data": {promotion{0, true, false}, false, true},
		"a crash after promotion":  {promotion{139, true, true}, false, true},
	} {
		symptoms, err := judge(c.promotion)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}

func TestPartlyCopied(t *testing.T) {
	const (
		mine     = `{"name": "tc-user", "namespace": {"type": "user"}}`
		complete = `{"name": "m1", "namespace": {"type": "mirror", "state": "non-primary", "complete": true}}`
		partial  = `{"name": "m2", "namespace": {"type": "mirror", "state": "non-primary", "complete": false}}`
	)
	for name, c := range map[string]struct {
		listing  string
		withUser bool
		want     bool
	}{
		"with the snapshot":       {complete + "," + mine + "," + partial, true, true},
		"without it":              {complete + "," + partial, false, true},
		"the snapshot is missing": {complete + "," + partial, true, false},
		"all is complete":         {complete, false, false},
		"nothing after it":        {complete + "," + mine, true, false},
		"no snapshot":             {"", false, false},
	} {
		var snapshots []snapshot
		if err := json.Unmarshal([]byte("["+c.listing+"]"), &snapshots); err != nil {
			t.Fatal(err)
		}
		if got := partlyCopied(snapshots, c.withUser); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
		if got, want := copied(snapshots), name == "all is complete"; got != want {
			t.Errorf("%s: complete: got %v", name, got)
		}
	}
}
