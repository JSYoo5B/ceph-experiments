package pg_merge_primary_override

import (
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseMergeMapReadsCountsAndOverrides(t *testing.T) {
	dump := `{"epoch":43,"pools":[
		{"pool":2,"pool_name":"target","pg_num":2,"pg_placement_num":1,"pg_num_target":1,"pg_placement_num_target":1,"pg_num_pending":2},
		{"pool":3,"pool_name":"control","pg_num":2,"pg_placement_num":2,"pg_num_target":2,"pg_placement_num_target":2,"pg_num_pending":2}],
		"pg_upmap_primaries":[{"pgid":"2.1","primary_osd":1},{"pgid":"3.1","primary_osd":0}]}`
	got, err := parseMergeMap([]byte(dump))
	if err != nil {
		t.Fatal(err)
	}
	want := mergeMap{Epoch: 43,
		Pools: map[string]poolCounts{
			"target":  {ID: 2, PGNum: 2, Target: 1, PGPNum: 1, Pending: 2},
			"control": {ID: 3, PGNum: 2, Target: 2, PGPNum: 2, Pending: 2}},
		// osd.0 is an OSD, not a missing value.
		Primaries: map[string]int{"2.1": 1, "3.1": 0}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("map = %+v, want %+v", got, want)
	}
	// A map without pools or overrides is an observation.
	if got, err := parseMergeMap([]byte(`{"epoch":1,"pools":[],"pg_upmap_primaries":[]}`)); err != nil || len(got.Pools) != 0 || len(got.Primaries) != 0 {
		t.Fatalf("empty map = %+v, %v", got, err)
	}
}

func TestParseMergeMapRefusesMissingFields(t *testing.T) {
	pool := `{"pool":2,"pool_name":"target","pg_num":2,"pg_placement_num":1,"pg_num_target":1,"pg_num_pending":2}`
	for name, dump := range map[string]string{
		"not JSON":                       `Error ENOENT`,
		"no epoch":                       `{"pools":[],"pg_upmap_primaries":[]}`,
		"no pool list":                   `{"epoch":1,"pg_upmap_primaries":[]}`,
		"null pool list":                 `{"epoch":1,"pools":null,"pg_upmap_primaries":[]}`,
		"no override list":               `{"epoch":1,"pools":[]}`,
		"null override list":             `{"epoch":1,"pools":[],"pg_upmap_primaries":null}`,
		"pool without a name":            `{"epoch":1,"pools":[` + strings.Replace(pool, `"pool_name":"target",`, ``, 1) + `],"pg_upmap_primaries":[]}`,
		"pool without an ID":             `{"epoch":1,"pools":[` + strings.Replace(pool, `"pool":2,`, ``, 1) + `],"pg_upmap_primaries":[]}`,
		"pool without pg_num":            `{"epoch":1,"pools":[` + strings.Replace(pool, `"pg_num":2,`, ``, 1) + `],"pg_upmap_primaries":[]}`,
		"pool with a null pg_num":        `{"epoch":1,"pools":[` + strings.Replace(pool, `"pg_num":2,`, `"pg_num":null,`, 1) + `],"pg_upmap_primaries":[]}`,
		"pool without pgp_num":           `{"epoch":1,"pools":[` + strings.Replace(pool, `"pg_placement_num":1,`, ``, 1) + `],"pg_upmap_primaries":[]}`,
		"pool without a target":          `{"epoch":1,"pools":[` + strings.Replace(pool, `"pg_num_target":1,`, ``, 1) + `],"pg_upmap_primaries":[]}`,
		"pool without a pending":         `{"epoch":1,"pools":[` + strings.Replace(pool, `,"pg_num_pending":2`, ``, 1) + `],"pg_upmap_primaries":[]}`,
		"two pools of one name":          `{"epoch":1,"pools":[` + pool + `,` + pool + `],"pg_upmap_primaries":[]}`,
		"override without a PG":          `{"epoch":1,"pools":[],"pg_upmap_primaries":[{"primary_osd":1}]}`,
		"override without an OSD":        `{"epoch":1,"pools":[],"pg_upmap_primaries":[{"pgid":"2.1"}]}`,
		"override with a null OSD":       `{"epoch":1,"pools":[],"pg_upmap_primaries":[{"pgid":"2.1","primary_osd":null}]}`,
		"override of no OSD":             `{"epoch":1,"pools":[],"pg_upmap_primaries":[{"pgid":"2.1","primary_osd":-1}]}`,
		"override of the placeholder":    `{"epoch":1,"pools":[],"pg_upmap_primaries":[{"pgid":"2.1","primary_osd":2147483647}]}`,
		"two overrides of one PG":        `{"epoch":1,"pools":[],"pg_upmap_primaries":[{"pgid":"2.1","primary_osd":1},{"pgid":"2.1","primary_osd":2}]}`,
		"override list of another shape": `{"epoch":1,"pools":[],"pg_upmap_primaries":{"2.1":1}}`,
	} {
		if got, err := parseMergeMap([]byte(dump)); err == nil {
			t.Errorf("%s: read as %+v", name, got)
		}
	}
}

// TestOutcome feeds synthetic samples. They are no evidence of what a manager does with a
// primary override.
func TestOutcome(t *testing.T) {
	plan := mergePlan{Source: "2.1", Parent: "2.0", ParentOSD: 1, Control: "3.0", ControlOSD: 0}
	clean := func(acting ...int) pgReport {
		return pgReport{State: "active+clean", Primary: acting[0], Acting: acting}
	}
	blocked := mergeSample{Ready: true, Counts: poolCounts{ID: 2, PGNum: 2, Target: 1, PGPNum: 1, Pending: 2}, Primaries: map[string]int{"2.0": 1, "3.0": 0},
		PGs: map[string]pgReport{"2.0": clean(1, 2, 0), "2.1": clean(0, 2, 1)}}
	merged := mergeSample{Ready: true, Counts: poolCounts{ID: 2, PGNum: 1, Target: 1, PGPNum: 1, Pending: 1}, Primaries: map[string]int{"3.0": 0},
		PGs: map[string]pgReport{"2.0": clean(0, 2, 1)}}
	// change returns a copy of sample after edit.
	change := func(sample mergeSample, edit func(*mergeSample)) mergeSample {
		sample.Primaries, sample.PGs = maps.Clone(sample.Primaries), maps.Clone(sample.PGs)
		edit(&sample)
		return sample
	}
	// The PG count was never reduced, the count is reached with the override of the parent
	// still in the OSDMap, and a merge is under way.
	untouched := change(blocked, func(s *mergeSample) { s.Counts = poolCounts{ID: 2, PGNum: 2, Target: 2, PGPNum: 2, Pending: 2} })
	stale := change(merged, func(s *mergeSample) { s.Primaries["2.0"] = 1 })
	merging := change(blocked, func(s *mergeSample) { s.Counts.Pending = 1; delete(s.Primaries, "2.0"); s.PGs["2.0"] = clean(0, 2, 1) })
	// every returns samples taken one interval apart, the first at 0.
	every := func(interval time.Duration, samples ...mergeSample) []mergeSample {
		for i := range samples {
			samples[i].At = time.Duration(i) * interval
		}
		return samples
	}
	at := func(at time.Duration, sample mergeSample) mergeSample {
		sample.At = at
		return sample
	}
	// then returns a blocked sample and a changed one after the hold.
	then := func(edit func(*mergeSample)) []mergeSample { return every(mergeHold, blocked, change(blocked, edit)) }
	report := func(state string, primary int, acting ...int) pgReport {
		return pgReport{State: state, Primary: primary, Acting: acting}
	}
	half := mergeHold / 2
	for name, c := range map[string]struct {
		samples []mergeSample
		want    string
		// err is a part of the error, for samples without an outcome.
		err string
	}{
		"blocked for the hold":                                  {samples: every(half, blocked, blocked, blocked), want: mergeBlocked},
		"blocked for the hold after the PGs were placed anew":   {samples: every(half, merging, blocked, blocked, blocked), want: mergeBlocked},
		"blocked for the hold after the PG count was untouched": {samples: every(half, untouched, blocked, blocked, blocked), want: mergeBlocked},
		"merged at once":                 {samples: every(0, merged), want: mergeMerged},
		"merged after a merge under way": {samples: every(5*time.Second, merging, merged), want: mergeMerged},
		"merged after it looked blocked": {samples: every(half, blocked, blocked, blocked, merged), want: mergeMerged},

		"no sample":                               {want: mergeMoving},
		"blocked for less than the hold":          {samples: every(mergeHold-time.Second, blocked, blocked), want: mergeMoving},
		"blocked for less than the hold at last":  {samples: every(half, blocked, blocked, merging, blocked, blocked), want: mergeMoving},
		"blocked in one sample only":              {samples: every(0, blocked), want: mergeMoving},
		"a merge under way at the end":            {samples: every(mergeHold, blocked, blocked, merging), want: mergeMoving},
		"merged, then two PGs again":              {samples: every(mergeHold, merged, blocked), want: mergeMoving},
		"the PG count was never reduced":          {samples: every(mergeHold, untouched, untouched), want: mergeMoving},
		"the count is reached with the override":  {samples: every(mergeHold, stale, stale), want: mergeMoving},
		"no reports of a merged pool":             {samples: every(0, change(merged, func(s *mergeSample) { s.Ready = false })), want: mergeMoving},
		"the merged PG has no primary":            {samples: every(0, change(merged, func(s *mergeSample) { s.PGs["2.0"] = report("active+clean", -1, 0, 2, 1) })), want: mergeMoving},
		"the merged PG has no acting set":         {samples: every(0, change(merged, func(s *mergeSample) { s.PGs["2.0"] = report("active+clean", 0) })), want: mergeMoving},
		"no reports while blocked":                {samples: then(func(s *mergeSample) { s.Ready = false }), want: mergeMoving},
		"the source is not reported":              {samples: then(func(s *mergeSample) { delete(s.PGs, "2.1") }), want: mergeMoving},
		"the source is not clean":                 {samples: then(func(s *mergeSample) { s.PGs["2.1"] = report("active+recovering", 0, 0, 2, 1) }), want: mergeMoving},
		"the source has no primary":               {samples: then(func(s *mergeSample) { s.PGs["2.1"] = report("active+clean", -1, 0, 2, 1) }), want: mergeMoving},
		"the source has no acting set":            {samples: then(func(s *mergeSample) { s.PGs["2.1"] = report("active+clean", 0) }), want: mergeMoving},
		"the source has a primary of another set": {samples: then(func(s *mergeSample) { s.PGs["2.1"] = report("active+clean", 3, 0, 2, 1) }), want: mergeMoving},
		"the acting sets miss an OSD": {samples: then(func(s *mergeSample) {
			s.PGs["2.1"], s.PGs["2.0"] = clean(0, 2, noOSD), clean(1, 2, noOSD)
		}), want: mergeMoving},
		"the parent has no acting set":         {samples: then(func(s *mergeSample) { s.PGs["2.0"] = report("active+clean", 1) }), want: mergeMoving},
		"the parent has another primary":       {samples: then(func(s *mergeSample) { s.PGs["2.0"] = report("active+clean", 2, 1, 2, 0) }), want: mergeMoving},
		"the placement count is not reduced":   {samples: then(func(s *mergeSample) { s.Counts.PGPNum = 2 }), want: mergeMoving},
		"the acting sets are equal":            {samples: then(func(s *mergeSample) { s.PGs["2.1"] = clean(1, 2, 0) }), want: mergeMoving},
		"the PGs are on different OSDs":        {samples: then(func(s *mergeSample) { s.PGs["2.1"] = clean(0, 2, 3) }), want: mergeMoving},
		"the override is gone without a merge": {samples: then(func(s *mergeSample) { delete(s.Primaries, "2.0") }), want: mergeMoving},

		"two samples at one time":             {samples: every(0, blocked, merged), err: "does not follow"},
		"a sample before its predecessor":     {samples: []mergeSample{at(mergeHold, blocked), at(0, blocked), at(3*mergeHold, blocked)}, err: "does not follow"},
		"an older OSDMap in a later sample":   {samples: every(time.Second, change(blocked, func(s *mergeSample) { s.Epoch = 44 }), change(merged, func(s *mergeSample) { s.Epoch = 43 })), err: "does not follow"},
		"no control override while blocked":   {samples: then(func(s *mergeSample) { delete(s.Primaries, "3.0") }), err: "control not established"},
		"no control override before":          {samples: every(half, change(merging, func(s *mergeSample) { delete(s.Primaries, "3.0") }), blocked, blocked, blocked), err: "control not established"},
		"no control override after the merge": {samples: every(0, change(merged, func(s *mergeSample) { delete(s.Primaries, "3.0") })), err: "control not established"},
		"another OSD in the control override": {samples: every(0, change(merged, func(s *mergeSample) { s.Primaries["3.0"] = 2 })), err: "another fault"},
		"another OSD in the parent override":  {samples: then(func(s *mergeSample) { s.Primaries["2.0"] = 2 }), err: "another fault"},
		"an override of the source":           {samples: every(0, change(blocked, func(s *mergeSample) { s.Primaries["2.1"] = 2 })), err: "another fault"},
		"an override of another pool":         {samples: every(0, change(merged, func(s *mergeSample) { s.Primaries["4.0"] = 2 })), err: "another fault"},
	} {
		got, err := plan.outcome(c.samples)
		if got != c.want || (err != nil) != (c.err != "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: got %q, %v, want %q, error %q", name, got, err, c.want, c.err)
		}
	}
}

func TestPGReportActiveClean(t *testing.T) {
	for state, want := range map[string]bool{
		"active+clean":                true,
		"active+clean+scrubbing+deep": true,
		"active":                      false,
		"clean":                       false,
		"active+recovering":           false,
		"peering":                     false,
		"inactive+unclean":            false,
		"":                            false,
	} {
		if got := (pgReport{State: state}).activeClean(); got != want {
			t.Errorf("%q: active and clean = %t, want %t", state, got, want)
		}
	}
}

func TestMergePrimariesNeedsBothPGsServed(t *testing.T) {
	served := map[string]pgReport{
		"2.0": {State: "active+clean", Primary: 0, Acting: []int{0, 2, 1}},
		"2.1": {State: "active+clean", Primary: 1, Acting: []int{1, 0, 2}},
	}
	if source, parent, err := mergePrimaries(served, "2.1", "2.0"); err != nil || source != 1 || parent != 0 {
		t.Fatalf("primaries = %d, %d, %v, want 1, 0", source, parent, err)
	}
	// The primary is the reported one, not the first member of the set.
	reordered := map[string]pgReport{"2.0": {State: "active+clean", Primary: 2, Acting: []int{0, 2, 1}}, "2.1": served["2.1"]}
	if _, parent, err := mergePrimaries(reordered, "2.1", "2.0"); err != nil || parent != 2 {
		t.Fatalf("parent primary = %d, %v, want 2", parent, err)
	}
	for name, parent := range map[string]*pgReport{
		"a PG that is not reported":     nil,
		"a PG without a state":          {Primary: 0, Acting: []int{0, 2, 1}},
		"a PG that is peering":          {State: "peering", Primary: 0, Acting: []int{0, 2, 1}},
		"a PG without an acting set":    {State: "active+clean", Primary: 0},
		"a PG with an empty acting set": {State: "active+clean", Primary: 0, Acting: []int{}},
		"a PG without a primary":        {State: "active+clean", Primary: -1, Acting: []int{0, 2, 1}},
		"a PG with a missing primary":   {State: "active+clean", Primary: noOSD, Acting: []int{noOSD, 2, 1}},
		"a PG with a missing member":    {State: "active+clean", Primary: 0, Acting: []int{0, noOSD, 1}},
		"a PG with a negative member":   {State: "active+clean", Primary: 0, Acting: []int{0, -1, 1}},
		"a primary outside the set":     {State: "active+clean", Primary: 3, Acting: []int{0, 2, 1}},
		"a zero report (primary osd.0)": {},
	} {
		pgs := map[string]pgReport{"2.1": served["2.1"]}
		if parent != nil {
			pgs["2.0"] = *parent
		}
		for _, order := range [][2]string{{"2.1", "2.0"}, {"2.0", "2.1"}} {
			if a, b, err := mergePrimaries(pgs, order[0], order[1]); err == nil {
				t.Errorf("%s: primaries read as %d and %d", name, a, b)
			}
		}
	}
}

func TestCheckControl(t *testing.T) {
	plan := mergePlan{ControlCounts: poolCounts{ID: 3, PGNum: 2, Target: 2, PGPNum: 2, Pending: 2}}
	m := mergeMap{Pools: map[string]poolCounts{controlPool: plan.ControlCounts}}
	if err := plan.checkControl(m); err != nil {
		t.Fatal(err)
	}
	for _, edit := range []func(*poolCounts){
		func(c *poolCounts) { c.ID++ }, func(c *poolCounts) { c.PGNum-- }, func(c *poolCounts) { c.Target-- }, func(c *poolCounts) { c.PGPNum-- }, func(c *poolCounts) { c.Pending-- },
	} {
		changed := plan.ControlCounts
		edit(&changed)
		m.Pools[controlPool] = changed
		if plan.checkControl(m) == nil {
			t.Errorf("accepted changed control %+v", changed)
		}
	}
	delete(m.Pools, controlPool)
	if plan.checkControl(m) == nil {
		t.Error("accepted missing control")
	}
}
