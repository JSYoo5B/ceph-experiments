package lua_copyfrom_access_crashes_gateway_test

import "testing"

const crash = "*** Caught signal (Segmentation fault) **\n in thread ffff thread_name:radosgw\n"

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
	for name, c := range map[string]struct {
		copied                bool
		gateway               gateway
		reproduced, wantError bool
	}{
		"crashed without an answer":     {false, gateway{Crash: crash}, true, false},
		"crashed after the answer":      {true, gateway{Crash: crash}, true, false},
		"copied and logged":             {true, gateway{Running: true, Logged: true}, false, false},
		"copied, but nothing logged":    {true, gateway{Running: true}, false, true},
		"logged, but not copied":        {false, gateway{Running: true, Logged: true}, false, true},
		"crashed after the script":      {true, gateway{Logged: true, Crash: crash}, false, true},
		"another signal":                {false, gateway{Crash: "*** Caught signal (Aborted) **\n"}, false, true},
		"the gateway stopped otherwise": {false, gateway{}, false, true},
	} {
		symptoms, err := judge(c.copied, c.gateway)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
