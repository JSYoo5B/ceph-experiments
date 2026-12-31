package subvolume_deauthorize_drops_mon_cap

import (
	_ "embed"
	"encoding/json"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// useFileProgram mounts a subvolume with libcephfs, because the container has no mount.
//
//go:embed use_file_as_client.py
var useFileProgram string

// capabilities are those of a key.
type capabilities struct{ Mon, MDS, OSD string }

func (c capabilities) mdsAllows(path string) bool { return strings.Contains(c.MDS, "path="+path) }

// use tells whether a client could mount the subvolume, and whether the file in it had the
// right data. Error is that of the mount.
type use struct {
	Mounted, Data bool
	Error         string
}

var usable = use{Mounted: true, Data: true}

// createSubvolume creates a subvolume in which everybody may write and returns its path.
func createSubvolume(lab *harness.Lab, name string) string {
	lab.T.Helper()
	lab.Exec("ceph", "fs", "subvolume", "create", lab.FS.FilesystemName, name, "--mode", "777")
	path := lab.Exec("ceph", "fs", "subvolume", "getpath", lab.FS.FilesystemName, name)
	if path == "" {
		lab.T.Fatalf("the subvolume %s has no path", name)
	}
	return path
}

// readCapabilities reads the capabilities of a user. The answer has the key too, so it is
// never printed.
func readCapabilities(lab *harness.Lab, user string) capabilities {
	lab.T.Helper()
	var entities []struct {
		Caps capabilities `json:"caps"`
	}
	answer := lab.Exec("ceph", "auth", "get", "client."+user, "--format", "json")
	if err := json.Unmarshal([]byte(answer), &entities); err != nil || len(entities) != 1 {
		lab.T.Fatalf("%d entities for client.%s: %v", len(entities), user, err)
	}
	lab.T.Logf("capabilities of client.%s: %+v", user, entities[0].Caps)
	return entities[0].Caps
}

// writeFile writes the file in a subvolume and reads it again.
func writeFile(lab *harness.Lab, user, path string) use { return useFile(lab, user, path, "write") }

func readFile(lab *harness.Lab, user, path string) use { return useFile(lab, user, path, "read") }

func useFile(lab *harness.Lab, user, path, action string) use {
	lab.T.Helper()
	keyring := "/tmp/" + user + ".keyring"
	lab.Exec("ceph", "auth", "get", "client."+user, "-o", keyring)
	got := harness.Decode[use](lab.T, lab.Python(useFileProgram, user, keyring, lab.FS.FilesystemName, path, action))
	lab.T.Logf("%s as client.%s: %+v", action, user, got)
	return got
}

func requireMonitorCapability(t *testing.T, c capabilities) {
	t.Helper()
	if c.Mon == "" {
		t.Fatalf("control not established: the key has no capability for the monitors: %+v", c)
	}
}

func requireMDSCapabilities(t *testing.T, c capabilities, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if !c.mdsAllows(path) {
			t.Fatalf("condition not established: the key has no MDS capability for %s: %+v", path, c)
		}
	}
}

func requireNoMDSCapability(t *testing.T, c capabilities, path string) {
	t.Helper()
	if c.mdsAllows(path) {
		t.Fatalf("condition not established: the key still has an MDS capability for %s: %+v", path, c)
	}
}

func requireUsable(t *testing.T, u use) {
	t.Helper()
	if u != usable {
		t.Fatalf("control not established: the key cannot be used for the first subvolume: %+v", u)
	}
}
