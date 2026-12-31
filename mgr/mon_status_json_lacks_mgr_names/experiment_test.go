package mon_status_json_lacks_mgr_names

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type formatCase struct {
	options []string
	// parse reads the part of the status about the managers.
	parse func(string) (managers, error)
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestStatusNamesManagers reads the managers from the cluster status in each format.
func TestStatusNamesManagers(t *testing.T) {
	// The cases share the cluster, because they only read its status.
	lab := harness.Start(t)
	startManager(lab, "tc-standby-1")
	startManager(lab, "tc-standby-2")
	for name, c := range map[string]formatCase{
		"plain": {
			options: nil, parse: parsePlain,
			reproducesOnAffected: false,
		},
		"json": {
			options: []string{"--format", "json"}, parse: parseJSON,
			reproducesOnAffected: true,
		},
		"json-pretty": {
			options: []string{"--format", "json-pretty"}, parse: parseJSON,
			reproducesOnAffected: true,
		},
		"xml": {
			options: []string{"--format", "xml"}, parse: parseXML,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testStatus(lab.In(t), c) })
	}
}

func testStatus(lab *harness.Lab, c formatCase) {
	// Given an active manager and two standbys, which ceph mgr dump names.
	want := waitManagers(lab, "tc-standby-1", "tc-standby-2")

	// When the status of the cluster is read.
	got, err := c.parse(lab.Exec(append([]string{"ceph", "status"}, c.options...)...))
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("%+v", got)

	// Then it has the names of all managers and a time for the active one. The defect is
	// reproduced if it only has the number of standbys.
	if !c.reproducesOnAffected {
		requireSame(lab.T, got, want)
		return
	}
	switch {
	case got.equal(managers{Count: 2}):
		lab.Reproduced("the structured status has the number of standby managers, but no name and no time")
	case got.equal(want):
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the status has neither only the number of standbys nor all facts: %+v, want %+v", got, want)
	}
}
