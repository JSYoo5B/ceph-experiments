package failback_aborts_secondary_gateway_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the gateway aborts":     {observation{Crash: outOfRange}, true, false},
		"the user arrives":       {observation{Running: true, Synced: true}, false, false},
		"the user does not":      {observation{Running: true}, false, true},
		"the gateway just stops": {observation{}, false, true},
		"another assertion":      {observation{Crash: "next"}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}

func TestCrashReport(t *testing.T) {
	const failed = "stl_vector.h:1045: operator[](size_type): Assertion '__n < this->size()' failed.\n"
	for log, want := range map[string]string{
		failed + "*** Caught signal (Aborted) **\n": outOfRange,
		failed:                             "",
		"*** Caught signal (Aborted) **\n": "",
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}
