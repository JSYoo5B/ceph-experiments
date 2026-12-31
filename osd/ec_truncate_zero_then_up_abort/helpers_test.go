package ec_truncate_zero_then_up_abort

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

func TestOSDs(t *testing.T) {
	up, down := osd{Running: true}, osd{Assertion: assertion}
	for name, c := range map[string]struct {
		osds            []osd
		aborted, allRun bool
	}{
		"all run":           {[]osd{up, up, up}, false, true},
		"two aborted":       {[]osd{down, up, down}, true, false},
		"all aborted":       {[]osd{down, down, down}, true, false},
		"one just stopped":  {[]osd{down, {}, up}, false, false},
		"another assertion": {[]osd{down, {Assertion: "ceph_assert(x)"}, up}, false, false},
		"one started again": {[]osd{down, {Running: true, Assertion: assertion}, up}, false, false},
	} {
		if abortedOnSizes(c.osds) != c.aborted || allRun(c.osds) != c.allRun {
			t.Errorf("%s: aborted %t, all run %t", name, abortedOnSizes(c.osds), allRun(c.osds))
		}
	}
}
