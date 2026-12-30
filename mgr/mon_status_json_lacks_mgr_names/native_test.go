package mon_status_json_lacks_mgr_names_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestStatusNamesManagers reports whether the structured status lacks the names of the
// managers that the plain status has.
func TestStatusNamesManagers(t *testing.T) {
	// Given an active manager and two standbys, which ceph mgr dump and the plain status name.
	lab := harness.Start(t)
	standbys := []string{"tc-standby-1", "tc-standby-2"}
	for _, name := range standbys {
		startManager(lab, name)
	}
	dump := waitStandbys(t, lab, standbys)
	plain, err := parsePlain(lab.Exec("ceph", "status"))
	if err != nil || !plain.equal(dump) {
		t.Fatalf("control not established: the plain status has %+v (%v), ceph mgr dump %+v", plain, err, dump)
	}

	// When the status is read in the structured formats.
	formats := map[string]structured{}
	for name, parse := range map[string]func(string) (structured, error){"json": parseJSON, "json-pretty": parseJSON, "xml": parseXML} {
		got, err := parse(lab.Exec("ceph", "status", "--format", name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		t.Logf("%s: %+v", name, got)
		formats[name] = got
	}

	// Then an affected version has only the number of standbys there, and a fixed one has the
	// facts of the plain status.
	lab.Report(judge(plain, formats))
}

// startManager starts a manager in the client container. It goes to the background.
func startManager(lab *harness.Lab, name string) {
	lab.Exec("sh", "-ec", `mkdir -p "/var/lib/ceph/mgr/ceph-$1"
ceph auth get-or-create "mgr.$1" mon 'allow profile mgr' osd 'allow *' mds 'allow *' -o "/var/lib/ceph/mgr/ceph-$1/keyring" >/dev/null
ceph-mgr -i "$1" </dev/null >/dev/null 2>&1`, "sh", name)
}

// waitStandbys waits until ceph mgr dump has these standbys and an active manager.
func waitStandbys(t *testing.T, lab *harness.Lab, want []string) managers {
	t.Helper()
	type daemon struct {
		Name string `json:"name"`
	}
	type mgrMap struct {
		Active   string   `json:"active_name"`
		Change   string   `json:"active_change"`
		Standbys []daemon `json:"standbys"`
	}
	last, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(context.Context) (managers, bool, error) {
		m := harness.Decode[mgrMap](t, lab.Exec("ceph", "mgr", "dump", "--format", "json"))
		got := managers{Active: m.Active, Since: m.Change != ""}
		for _, d := range m.Standbys {
			got.Standbys = append(got.Standbys, d.Name)
		}
		slices.Sort(got.Standbys)
		return got, got.Active != "" && slices.Equal(got.Standbys, want), nil
	})
	if err != nil {
		t.Fatalf("condition not established: the managers are %+v: %v", last.Value, err)
	}
	return last.Value
}
