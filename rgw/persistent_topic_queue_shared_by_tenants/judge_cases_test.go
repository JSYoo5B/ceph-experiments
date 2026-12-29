package persistent_topic_queue_shared_by_tenants_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		outcome   outcome
		symptoms  int
		wantError bool
	}{
		"all arrive":                   {intact, 0, false},
		"both are lost":                {outcome{LaterStatus: 200}, 2, false},
		"one is lost, an upload fails": {outcome{LaterStatus: 404, LaterCode: "NoSuchKey"}, 2, false},
		"only the waiting one is lost": {outcome{LaterStatus: 200, Later: true}, 1, false},
		"only the later one is lost":   {outcome{Queued: true, LaterStatus: 200}, 1, false},
		"an event of a failed upload":  {outcome{Queued: true, LaterStatus: 500, Later: true}, 0, true},
	} {
		symptoms, err := judge(c.outcome)
		if (err != nil) != c.wantError || len(symptoms) != c.symptoms {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
