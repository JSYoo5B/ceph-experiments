package limited_client_aborts_mon_when_default_fs_hidden

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

const (
	admin = "client.admin"
	// limited may only use the filesystem tc-b.
	limited = "client.tc-limited"
	keyring = "/tmp/tc-limited.keyring"
)

// createHidden creates the filesystem tc-a, which gets no MDS.
func createHidden(lab *harness.Lab) {
	lab.T.Helper()
	for _, pool := range []string{"tc-a-metadata", "tc-a-data"} {
		lab.Exec("ceph", "osd", "pool", "create", pool, "8")
	}
	lab.Exec("ceph", "fs", "new", "tc-a", "tc-a-metadata", "tc-a-data")
}

// authorizeLimited creates the client, whose key only the client container has.
func authorizeLimited(lab *harness.Lab) {
	lab.T.Helper()
	lab.Exec("sh", "-ec", `ceph fs authorize tc-b "$0" / rw > "$1"`, limited, keyring)
}

// reply is the answer to a command, if there was one. Address is that of the MDS.
type reply struct {
	Answered bool
	ExitCode int
	Address  string
}

func (r reply) failed() bool { return r.Answered && r.ExitCode != 0 }

// readRank asks for the metadata of the MDS of rank 0 of the default filesystem. A client that
// loses its monitor sends the command again to the next one and gets no answer once the quorum
// is lost, so the command has 45 seconds.
func readRank(lab *harness.Lab, client string) reply {
	lab.T.Helper()
	args := []string{"ceph", "--name", client, "mds", "metadata", "0", "--format", "json"}
	if client == limited {
		args = append(args, "--keyring", keyring)
	}
	result, err := lab.Cluster.RunNativeCommand(lab.Ctx, lab.Client, ceph.NativeCommand{
		Argv: args, Timeout: 45 * time.Second, MaxStdout: 64 << 10, MaxStderr: 16 << 10, Label: "mds metadata",
	})
	if err != nil && !(result.TimedOut && errors.Is(err, ceph.ErrNativeCommandIncomplete)) {
		lab.T.Fatalf("%q: %v", args, err)
	}
	r := reply{Answered: !result.TimedOut, ExitCode: result.ExitCode}
	if r.Answered && r.ExitCode == 0 {
		var mds struct {
			Address string `json:"addr"`
		}
		if err := json.Unmarshal([]byte(result.Stdout), &mds); err != nil {
			lab.T.Fatalf("%q: %v: %s", args, err, result.Stdout)
		}
		r.Address = mds.Address
	}
	lab.T.Logf("%q: %+v %s", args, r, result.Stderr)
	return r
}

func requireMDS(t *testing.T, r reply) {
	t.Helper()
	if !r.Answered || r.ExitCode != 0 || r.Address == "" {
		t.Fatalf("control not established: the command has the result %+v", r)
	}
}

func requireError(t *testing.T, r reply) {
	t.Helper()
	if !r.failed() {
		t.Fatalf("control not established: the command has the result %+v, want an error", r)
	}
}
