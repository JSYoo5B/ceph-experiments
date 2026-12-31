package stretch_bad_mon_location_abort

import "github.com/JSYoo5B/ceph-experiments/internal/harness"

// addRule adds the rule for the OSDs of a stretch cluster, which puts two copies into each
// datacenter. A command cannot make one, so this edits the CRUSH map.
const addRule = `set -e
cd "$(mktemp -d)"
ceph osd getcrushmap -o map
crushtool -d map -o text
cat >> text <<'EOF'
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
EOF
crushtool -c text -o map
ceph osd setcrushmap -i map
`

// enableStretchMode puts two OSDs and two monitors into each of the datacenters tc-dc1 and
// tc-dc2 and the fifth monitor, the tiebreaker, into tc-dc3. Then it enables stretch mode.
func enableStretchMode(lab *harness.Lab) {
	lab.T.Helper()
	tree := harness.Decode[struct {
		Nodes []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"nodes"`
	}](lab.T, lab.Exec("ceph", "osd", "tree", "--format", "json"))
	var hosts []string
	for _, node := range tree.Nodes {
		if node.Type == "host" {
			hosts = append(hosts, node.Name)
		}
	}
	mons := harness.Decode[struct {
		Names []string `json:"quorum_names"`
	}](lab.T, lab.Exec("ceph", "quorum_status", "--format", "json")).Names
	if len(hosts) != 4 || len(mons) != 5 {
		lab.T.Fatalf("got %d CRUSH hosts and %d monitors in quorum, want 4 and 5", len(hosts), len(mons))
	}
	for i, datacenter := range []string{"tc-dc1", "tc-dc2"} {
		lab.Exec("ceph", "osd", "crush", "add-bucket", datacenter, "datacenter", "root=default")
		for _, host := range hosts[2*i : 2*i+2] {
			lab.Exec("ceph", "osd", "crush", "move", host, "datacenter="+datacenter)
		}
		for _, mon := range mons[2*i : 2*i+2] {
			lab.Exec("ceph", "mon", "set_location", mon, "datacenter="+datacenter)
		}
	}
	lab.Exec("ceph", "mon", "set_location", mons[4], "datacenter=tc-dc3")
	lab.Exec("bash", "-c", addRule)
	lab.Exec("ceph", "mon", "set", "election_strategy", "connectivity")
	lab.Exec("ceph", "mon", "enable_stretch_mode", mons[4], "tc-stretch", "datacenter")
	enabled := harness.Decode[struct {
		Enabled bool `json:"stretch_mode"`
	}](lab.T, lab.Exec("ceph", "mon", "dump", "--format", "json")).Enabled
	if !enabled {
		lab.T.Fatal("condition not established: the monitor map is not in stretch mode")
	}
	lab.WaitClean(lab.Site)
}
