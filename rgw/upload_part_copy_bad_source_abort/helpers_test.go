package upload_part_copy_bad_source_abort

import "testing"

const (
	assertion = "radosgw: src/rgw/rgw_rados.cc:1: void RGWObjectCtx::set_atomic(const rgw_obj&): Assertion `!obj.empty()' failed.\n"
	signal    = "*** Caught signal (Aborted) **\n in thread ffff thread_name:radosgw\n"
)

func TestCrashReport(t *testing.T) {
	for log, want := range map[string]string{
		"started\n" + assertion + signal + " NOTE: a copy\n": assertion + signal,
		assertion:          "",
		signal:             "",
		signal + assertion: "",
		"":                 "",
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}

func TestAbortedOnEmptyName(t *testing.T) {
	for name, c := range map[string]struct {
		gateway gateway
		want    bool
	}{
		"the assertion":                 {gateway{Crash: assertion + signal}, true},
		"another assertion":             {gateway{Crash: "Assertion `x' failed.\n" + signal}, false},
		"an assertion of the library":   {gateway{Crash: "stl_vector.h:1: back(): Assertion '!this->empty()' failed.\n" + signal}, false},
		"the name only in the trace":    {gateway{Crash: "Assertion `x' failed.\n" + signal + " 1: " + emptyName + "\n"}, false},
		"the assertion, another signal": {gateway{Crash: assertion + "*** Caught signal (Segmentation fault) **\n"}, false},
		"no report":                     {gateway{}, false},
		"it still runs":                 {gateway{Running: true, Crash: assertion + signal}, false},
	} {
		if got := c.gateway.abortedOnEmptyName(); got != c.want {
			t.Errorf("%s: got %t", name, got)
		}
	}
}
