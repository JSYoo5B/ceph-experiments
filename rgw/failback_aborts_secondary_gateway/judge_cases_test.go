package failback_aborts_secondary_gateway_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the gateway aborts":     {observation{Crash: crash{outOfRange, 2}}, true, false},
		"the user arrives":       {observation{Running: true, Synced: true}, false, false},
		"the user does not":      {observation{Running: true}, false, true},
		"the gateway just stops": {observation{}, false, true},
		"another assertion":      {observation{Crash: crash{"next", 2}}, false, true},
		"another place":          {observation{Crash: crash{outOfRange, 0}}, false, true},
		"another period":         {observation{Crash: crash{outOfRange, 3}}, false, true},
	} {
		symptoms, err := judge(c.observation, 2)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}

func TestCrashReport(t *testing.T) {
	const failed = "stl_vector.h:1045: operator[](size_type): Assertion '__n < this->size()' failed.\n"
	const start = "7f6b  1 RGW-SYNC:meta: realm epoch=2 period id=52b8a0ea\n"
	const shard = "7f6b  1 RGW-SYNC:meta:shard[0]: start\n"
	const abort = "*** Caught signal (Aborted) **\n 4: abort()\n"
	const frame = " 10: (RGWRemoteMetaLog::run_sync(DoutPrefixProvider const*, optional_yield)+0x15a4)\n"
	const dump = "--- begin dump of recent events ---\n"
	for log, want := range map[string]crash{
		start + failed + abort + frame:                  {outOfRange, 2},
		failed + abort + start + frame + dump + shard:   {outOfRange, 2},
		start + shard + failed + abort + frame:          {outOfRange, 0},
		start + failed + abort + " 10: (RGWDataSync)\n": {outOfRange, 0},
		failed + abort + frame:                          {outOfRange, 0},
		start + failed + frame:                          {},
		start + abort + frame:                           {},
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %+v, want %+v", log, got, want)
		}
	}
}
