package fs_authorize_changes_existing_caps

import (
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// The client has all rights on the monitors, and rights for one namespace of one pool.
const (
	client  = "client.tc-app"
	keyring = "/tmp/tc-app.keyring"
	monCaps = "allow *"
	osdCaps = "allow rw pool=tc-own namespace=tc-space"
)

// caps are the capabilities of a client.
type caps struct {
	MDS string `json:"mds"`
	Mon string `json:"mon"`
	OSD string `json:"osd"`
}

// readCaps returns the capabilities of the client. The answer also has its key, so it is not
// printed.
func readCaps(lab *harness.Lab) caps {
	lab.T.Helper()
	entities := harness.Decode[[]struct {
		Caps caps `json:"caps"`
	}](lab.T, lab.Exec("ceph", "auth", "get", client, "--format", "json"))
	if len(entities) != 1 {
		lab.T.Fatalf("%s has %d entries", client, len(entities))
	}
	lab.T.Logf("%s: %+v", client, entities[0].Caps)
	return entities[0].Caps
}

// has tells whether one of the grants in list is grant.
func has(list, grant string) bool {
	for g := range strings.SplitSeq(list, ",") {
		if strings.TrimSpace(g) == grant {
			return true
		}
	}
	return false
}

// run runs a command and returns whether it succeeded, and its output.
func run(lab *harness.Lab, args ...string) (bool, string) {
	lab.T.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, append([]string{"timeout", "60"}, args...)...)
	if err != nil {
		lab.T.Fatalf("%q: %v", args, err)
	}
	lab.T.Logf("%q: exit code %d: %s", args, code, out)
	return code == 0, string(out)
}

// access is what the client can do.
type access struct {
	OwnPool, OtherPool, ChangeConfig bool
}

// tryAccess writes an object to the namespace of the client and to the other pool, and changes
// the central configuration, which needs more than the right to read on the monitors. A refusal
// must be about the permission.
func tryAccess(lab *harness.Lab) access {
	lab.T.Helper()
	try := func(args ...string) bool {
		lab.T.Helper()
		ok, out := run(lab, append(args, "--name", client, "--keyring", keyring)...)
		if !ok && !strings.Contains(out, "EACCES") && !strings.Contains(out, "Operation not permitted") {
			lab.T.Fatalf("%q failed for another reason than the permission", args)
		}
		return ok
	}
	return access{
		OwnPool:      try("rados", "--pool", "tc-own", "--namespace", "tc-space", "put", "tc-object", "/etc/hostname"),
		OtherPool:    try("rados", "--pool", "tc-other", "put", "tc-object", "/etc/hostname"),
		ChangeConfig: try("ceph", "config", "set", "client.tc-nobody", "debug_client", "1"),
	}
}
