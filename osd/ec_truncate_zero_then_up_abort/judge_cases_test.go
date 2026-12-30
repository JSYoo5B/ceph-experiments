package ec_truncate_zero_then_up_abort_test

import "testing"

const assertion = "ceph_assert(op.truncate->first == op.truncate->second)"

func TestFailedAssertion(t *testing.T) {
	const signal = "\n*** Caught signal (Aborted) **\n in thread ffff thread_name:tp_osd_tp\n"
	for log, want := range map[string]string{
		"ECTransaction.cc: 208: FAILED " + assertion + "\n" + signal: assertion,
		"ECTransaction.cc: 208: FAILED " + assertion:                 "",
		signal: "",
		signal + "ECTransaction.cc: 208: FAILED " + assertion: "",
		"": "",
	} {
		if got := failedAssertion(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}

func TestJudge(t *testing.T) {
	done := truncated{Answered: true, Size: 4096, Zeros: true}
	up := func(id int) osd { return osd{ID: id, Running: true} }
	down := func(id int) osd { return osd{ID: id, Assertion: assertion} }
	healthy := []osd{up(0), up(1), up(2)}
	for name, c := range map[string]struct {
		result                truncated
		osds                  []osd
		reproduced, wantError bool
	}{
		"two primaries aborted":    {truncated{}, []osd{down(0), up(1), down(2)}, true, false},
		"all aborted":              {truncated{}, []osd{down(0), down(1), down(2)}, true, false},
		"done":                     {done, healthy, false, false},
		"an OSD is missing":        {done, healthy[:2], false, true},
		"aborted, but done":        {done, []osd{down(0), up(1), up(2)}, false, true},
		"no answer from running":   {truncated{}, healthy, false, true},
		"an OSD stopped otherwise": {truncated{}, []osd{{ID: 0}, up(1), up(2)}, false, true},
		"another assertion":        {truncated{}, []osd{{ID: 0, Assertion: "ceph_assert(x)"}, up(1), up(2)}, false, true},
		"another size":             {truncated{Answered: true, Zeros: true}, healthy, false, true},
		"old bytes":                {truncated{Answered: true, Size: 4096}, healthy, false, true},
	} {
		symptoms, err := judge(c.result, c.osds)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
