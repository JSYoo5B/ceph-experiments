package stretch_election_stuck_after_return

import (
	"slices"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// addRule adds the rule for the pools of a stretch cluster, which puts two copies into each
// datacenter. A command cannot make one, so this edits the CRUSH map.
const addRule = `set -e
cd "$(mktemp -d)"
ceph osd getcrushmap -o map
crushtool -d map -o text
cat >> text <<'EOR'
rule tc-stretch {
	id 10
	type replicated
	step take tc-dc1
	step chooseleaf firstn 2 type host
	step emit
	step take tc-dc2
	step chooseleaf firstn 2 type host
	step emit
}
EOR
crushtool -c text -o map
ceph osd setcrushmap -i map
`

// datacenter has the daemons of one datacenter. Ranks are those of the monitors.
type datacenter struct {
	OSDs  []int
	Mons  []string
	Ranks []int
}

// node is an entry of the CRUSH tree. The children of a host are its OSDs.
type node struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Children []int  `json:"children"`
}

// enableStretchMode puts two OSDs and two monitors into each of the datacenters tc-dc1 and
// tc-dc2 and the fifth monitor, the tiebreaker, into tc-dc3. Then it enables stretch mode.
// It returns the daemons of tc-dc1 and tc-dc2.
func enableStretchMode(lab *harness.Lab) (first, second datacenter) {
	lab.T.Helper()
	hosts := harness.Decode[struct {
		Nodes []node `json:"nodes"`
	}](lab.T, lab.Exec("ceph", "osd", "tree", "--format", "json")).Nodes
	hosts = slices.DeleteFunc(hosts, func(n node) bool { return n.Type != "host" })
	mons := harness.Decode[struct {
		Names []string `json:"quorum_names"`
	}](lab.T, lab.Exec("ceph", "quorum_status", "--format", "json")).Names
	if len(hosts) != 4 || len(mons) != 5 {
		lab.T.Fatalf("got %d CRUSH hosts and %d monitors in quorum, want 4 and 5", len(hosts), len(mons))
	}
	var centers []datacenter
	for i, name := range []string{"tc-dc1", "tc-dc2"} {
		// The names of the monitors in quorum, here all of them, are in the order of the ranks.
		dc := datacenter{Mons: mons[2*i : 2*i+2], Ranks: []int{2 * i, 2*i + 1}}
		lab.Exec("ceph", "osd", "crush", "add-bucket", name, "datacenter", "root=default")
		for _, host := range hosts[2*i : 2*i+2] {
			lab.Exec("ceph", "osd", "crush", "move", host.Name, "datacenter="+name)
			dc.OSDs = append(dc.OSDs, host.Children...)
		}
		for _, mon := range dc.Mons {
			lab.Exec("ceph", "mon", "set_location", mon, "datacenter="+name)
		}
		centers = append(centers, dc)
	}
	tiebreaker := mons[4]
	lab.Exec("ceph", "mon", "set_location", tiebreaker, "datacenter=tc-dc3")
	lab.Exec("bash", "-c", addRule)
	lab.Exec("ceph", "mon", "set", "election_strategy", "connectivity")
	// The mode starts an election. A client that loses its monitor by this sends the command
	// again, and the second one is refused.
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "ceph", "mon", "enable_stretch_mode", tiebreaker, "tc-stretch", "datacenter")
	if err != nil || code != 0 && !strings.Contains(string(out), "stretch mode is already engaged") {
		lab.T.Fatalf("enable stretch mode: exit code %d, %v: %s", code, err, out)
	}
	if mode := readStretchMode(lab); !mode.Enabled || mode.degraded() {
		lab.T.Fatalf("condition not established: the OSD map has the stretch mode %+v", mode)
	}
	lab.WaitClean(lab.Site)
	lab.T.Logf("%+v", centers)
	return centers[0], centers[1]
}

// stretchMode is the part of the OSD map about the stretch mode. Degraded and Recovering
// are zero unless a datacenter is lost or has just returned.
type stretchMode struct {
	Enabled    bool `json:"stretch_mode_enabled"`
	Degraded   int  `json:"degraded_stretch_mode"`
	Recovering int  `json:"recovering_stretch_mode"`
}

func (m stretchMode) degraded() bool { return m.Degraded != 0 || m.Recovering != 0 }

func readStretchMode(lab *harness.Lab) stretchMode {
	lab.T.Helper()
	return harness.Decode[struct {
		Mode stretchMode `json:"stretch_mode"`
	}](lab.T, lab.Exec("ceph", "osd", "dump", "--format", "json")).Mode
}

// waitDegraded waits until the monitors have entered the degraded stretch mode.
func waitDegraded(lab *harness.Lab) {
	lab.T.Helper()
	start := time.Now()
	for !readStretchMode(lab).degraded() {
		if time.Since(start) > 5*time.Minute {
			lab.T.Fatalf("condition not established: no degraded stretch mode: %s", lab.Exec("ceph", "status"))
		}
		time.Sleep(time.Second)
	}
	lab.T.Logf("degraded stretch mode after %s", time.Since(start).Round(time.Second))
}

// stopDatacenter stops the OSDs and the monitors of dc.
func stopDatacenter(lab *harness.Lab, dc datacenter) {
	lab.T.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	stopped := 0
	for _, osd := range osds {
		if !slices.Contains(dc.OSDs, osd.ID) {
			continue
		}
		if err := osd.Stop(lab.Ctx, &grace); err != nil {
			lab.T.Fatal(err)
		}
		stopped++
	}
	if stopped != len(dc.OSDs) {
		lab.T.Fatalf("found %d OSDs of %+v", stopped, dc)
	}
	stopMonitors(lab, dc.Mons...)
}
