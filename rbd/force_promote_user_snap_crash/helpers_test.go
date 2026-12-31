package force_promote_user_snap_crash

import (
	"encoding/json"
	"testing"
)

func TestIncomplete(t *testing.T) {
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
		if got := incomplete(snapshots, c.withUser); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
		if got, want := copied(snapshots), name == "all is complete"; got != want {
			t.Errorf("%s: complete: got %v", name, got)
		}
	}
}
