package osd_destroy_during_kv_proposal_mon_abort

import (
	_ "embed"
	"fmt"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// destroyProgram sends the commands to the leader. It destroys an OSD with
// "osd destroy-actual", the command that the manager sends for "ceph osd destroy".
//
//go:embed destroy_osd_during_key_change.py
var destroyProgram string

// reply is the answer to a command.
type reply struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Refused int    `json:"refused"` // how often the answer was EAGAIN before this one
}

func (r *reply) succeeded() bool { return r != nil && r.Code == 0 }

// replies are the answers to the two commands. One without an answer is nil.
type replies struct {
	Set     *reply `json:"set"`
	Destroy *reply `json:"destroy"`
}

func (r replies) String() string {
	text := func(r *reply) string {
		if r == nil {
			return "no answer"
		}
		return fmt.Sprintf("%+v", *r)
	}
	return "config-key set: " + text(r.Set) + ", osd destroy: " + text(r.Destroy)
}

// stopOSD stops an OSD and marks it down.
func stopOSD(lab *harness.Lab, id int) {
	lab.T.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	for _, osd := range osds {
		if osd.ID != id {
			continue
		}
		timeout := 30 * time.Second
		if err := osd.Stop(lab.Ctx, &timeout); err != nil {
			lab.T.Fatal(err)
		}
		lab.Exec("ceph", "osd", "down", fmt.Sprint(id))
		return
	}
	lab.T.Fatalf("no container has osd.%d", id)
}

// destroyOSD destroys an OSD without another change.
func destroyOSD(lab *harness.Lab, leader monitorAt, id int) replies {
	lab.T.Helper()
	r := harness.Decode[replies](lab.T, lab.Python(destroyProgram, leader.address, fmt.Sprint(id)))
	lab.T.Logf("destroy osd.%d: %v", id, r)
	return r
}

// setKeyAndDestroyOSD sets a config-key and destroys the OSD after this time.
func setKeyAndDestroyOSD(lab *harness.Lab, leader monitorAt, key string, after time.Duration, id int) replies {
	lab.T.Helper()
	r := harness.Decode[replies](lab.T, lab.Python(destroyProgram, leader.address, fmt.Sprint(id), key, fmt.Sprint(after.Seconds())))
	lab.T.Logf("destroy osd.%d %s after the change of %s: %v", id, after, key, r)
	return r
}

func requireDestroyed(t *testing.T, r replies) {
	t.Helper()
	if !r.Destroy.succeeded() {
		t.Fatalf("control not established: the destruction without another change: %v", r)
	}
}
