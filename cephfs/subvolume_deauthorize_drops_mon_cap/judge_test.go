package subvolume_deauthorize_drops_mon_cap_test

import (
	"fmt"
	"strings"
)

// state has the capabilities of the key and what happened when it was used for the
// first subvolume.
type state struct {
	Caps struct{ Mon, MDS, OSD string }
	Use  use
}

// use tells whether the subvolume was mounted and its file had the right data.
type use struct {
	Mounted, Data bool
	Error         string
}

// observation has the paths of both subvolumes and the state of the key before and after
// it was deauthorized for the second one.
type observation struct {
	S1, S2        string
	Before, After state
}

// judge returns the symptom that the key has lost its capability for the monitors and
// cannot mount the first subvolume.
func judge(o observation) ([]string, error) {
	works := use{Mounted: true, Data: true}
	has := func(s state, path string) bool { return path != "" && strings.Contains(s.Caps.MDS, "path="+path) }
	switch {
	case o.Before.Use != works || o.Before.Caps.Mon == "" || !has(o.Before, o.S1) || !has(o.Before, o.S2):
		return nil, fmt.Errorf("control not established: %+v", o.Before)
	case !has(o.After, o.S1) || has(o.After, o.S2):
		return nil, fmt.Errorf("condition not established: the MDS capability after it is %q", o.After.Caps.MDS)
	case o.After.Caps.Mon == "" && !o.After.Use.Mounted:
		return []string{"a key cannot mount its other subvolumes after it was deauthorized for one"}, nil
	case o.After.Caps.Mon == "" || o.After.Use != works:
		return nil, fmt.Errorf("the key after it: %+v", o.After)
	}
	return nil, nil
}
