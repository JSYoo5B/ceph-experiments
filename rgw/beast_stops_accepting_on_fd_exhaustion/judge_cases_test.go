package beast_stops_accepting_on_fd_exhaustion_test

import "testing"

func TestCountRefusals(t *testing.T) {
	log := "1 accept failed: Too many open files\n1 accept failed: Connection reset by peer\n1 accept failed: Too many open files\n"
	if got := countRefusals(log); got != 2 {
		t.Errorf("got %d", got)
	}
}

func TestJudge(t *testing.T) {
	seen := func(before, after, flood, closed int) report {
		return report{Before: before, After: after, Limit: 164, Idle: 100, Flood: flood, Closed: closed}
	}
	up := gateway{Running: true, Refusals: 1}
	for name, c := range map[string]struct {
		report                report
		gateway               gateway
		reproduced, wantError bool
	}{
		"no answer":              {seen(200, 0, 164, 100), up, true, false},
		"an answer":              {seen(200, 200, 164, 100), up, false, false},
		"no answer before":       {seen(0, 0, 164, 100), up, false, true},
		"the limit was not hit":  {seen(200, 200, 150, 100), up, false, true},
		"nothing in the log":     {seen(200, 0, 164, 100), gateway{Running: true}, false, true},
		"it has no free ones":    {seen(200, 0, 164, 164), up, false, true},
		"the gateway ended":      {seen(200, 0, 164, 100), gateway{Refusals: 1}, false, true},
		"an error in the answer": {seen(200, 503, 164, 100), up, false, true},
	} {
		symptoms, err := judge(c.report, c.gateway)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
