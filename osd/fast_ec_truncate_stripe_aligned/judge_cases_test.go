package fast_ec_truncate_stripe_aligned_test

import "testing"

const crash = "*** Caught signal (Aborted) **\n in thread ffff thread_name:tp_osd_tp\n 5: (ECTransaction::WritePlanObj::WritePlanObj(hobject_t const&)+0x1)\n"

func TestCrashReport(t *testing.T) {
	for log, want := range map[string]string{
		"started\n" + crash + " NOTE: a copy of the executable is needed\n": crash,
		"started": "",
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}

func TestJudge(t *testing.T) {
	done := truncated{Answered: true, Size: stripe, Prefix: true}
	up := func(id int) osd { return osd{ID: id, Running: true} }
	down := func(id int) osd { return osd{ID: id, Crash: crash} }
	healthy := []osd{up(0), up(1), up(2)}
	for name, c := range map[string]struct {
		result                truncated
		osds                  []osd
		reproduced, wantError bool
	}{
		"two primaries aborted":    {truncated{}, []osd{down(0), up(1), down(2)}, true, false},
		"done":                     {done, healthy, false, false},
		"an OSD is missing":        {done, healthy[:2], false, true},
		"aborted, but done":        {done, []osd{down(0), up(1), up(2)}, false, true},
		"no answer from running":   {truncated{}, healthy, false, true},
		"an OSD stopped otherwise": {truncated{}, []osd{{ID: 0}, up(1), up(2)}, false, true},
		"aborted elsewhere":        {truncated{}, []osd{{ID: 0, Crash: "*** Caught signal (Aborted) **\n"}, up(1), up(2)}, false, true},
		"another size":             {truncated{Answered: true, Size: partial, Prefix: true}, healthy, false, true},
		"other bytes":              {truncated{Answered: true, Size: stripe}, healthy, false, true},
	} {
		symptoms, err := judge(c.result, c.osds)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
