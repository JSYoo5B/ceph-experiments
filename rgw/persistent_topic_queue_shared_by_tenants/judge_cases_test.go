package persistent_topic_queue_shared_by_tenants_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		outcome   outcome
		symptoms  int
		wantError bool
	}{
		"all arrive":                    {intact, 0, false},
		"the queue is removed":          {outcome{LaterStatus: 400, LaterCode: "InvalidArgument"}, 2, false},
		"another code":                  {outcome{LaterStatus: 400, LaterCode: "InvalidRequest"}, 0, true},
		"the gateway is busy":           {outcome{LaterStatus: 503, LaterCode: "SlowDown"}, 0, true},
		"it is busy, the event arrives": {outcome{Queued: true, LaterStatus: 503, LaterCode: "SlowDown"}, 0, true},
		"refused, the event arrives":    {outcome{Queued: true, LaterStatus: 400, LaterCode: "InvalidArgument"}, 0, true},
		"both are lost":                 {outcome{LaterStatus: 200}, 0, true},
		"only the waiting one is lost":  {outcome{LaterStatus: 200, Later: true}, 0, true},
		"only the later one is lost":    {outcome{Queued: true, LaterStatus: 200}, 0, true},
		"an event of a refused upload":  {outcome{Queued: true, LaterStatus: 400, LaterCode: "InvalidArgument", Later: true}, 0, true},
	} {
		symptoms, err := judge(c.outcome)
		if (err != nil) != c.wantError || len(symptoms) != c.symptoms {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
