package failback_aborts_secondary_gateway_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the gateway aborts":     {observation{Crash: crash{outOfRange, true}}, true, false},
		"the user arrives":       {observation{Running: true, Synced: true}, false, false},
		"the user does not":      {observation{Running: true}, false, true},
		"the gateway just stops": {observation{}, false, true},
		"another assertion":      {observation{Crash: crash{"next", true}}, false, true},
		"another vector":         {observation{Crash: crash{outOfRange, false}}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}

func TestCrashReport(t *testing.T) {
	const failed = "stl_vector.h:1045: operator[](size_type): Assertion '__n < this->size()' failed.\n"
	const abort = "*** Caught signal (Aborted) **\n 4: abort()\n"
	const frame = " 8: (RGWMetaSyncCR::operate(DoutPrefixProvider const*)+0x1a2b)\n"
	for log, want := range map[string]crash{
		failed + abort + frame: {outOfRange, true},
		failed + abort + " 8: (RGWDataSyncCR::operate(DoutPrefixProvider const*)+0x1a2b)\n": {outOfRange, false},
		failed + frame: {},
		abort + frame:  {},
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %+v, want %+v", log, got, want)
		}
	}
}
