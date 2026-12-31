package missing_command_argument_aborts_mon

import (
	_ "embed"
	"encoding/json"
	"maps"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	admin = "client.admin"
	// reader may only read from the monitors.
	reader  = "client.tc-reader"
	keyring = "/tmp/tc-reader.keyring"
)

// sendProgram sends a command through librados, because the ceph command refuses one without a
// required argument itself.
//
//go:embed send_command.py
var sendProgram string

// reply is the answer to a command, if there was one.
type reply struct {
	Answered bool   `json:"answered"`
	Code     int    `json:"code"`
	Message  string `json:"message"`
}

func (r reply) succeeded() bool { return r.Answered && r.Code == 0 }

// refusedFor tells whether the answer is EINVAL and names the argument.
func (r reply) refusedFor(argument string) bool {
	return r.Answered && r.Code == -22 && strings.Contains(r.Message, argument)
}

// createReader creates the client with the right to read from the monitors.
func createReader(lab *harness.Lab) {
	lab.T.Helper()
	lab.Exec("ceph", "auth", "get-or-create", reader, "mon", "allow r", "-o", keyring)
}

// send sends the command prefix with these arguments.
func send(lab *harness.Lab, client, prefix string, arguments map[string]any) reply {
	lab.T.Helper()
	command := map[string]any{"prefix": prefix}
	maps.Copy(command, arguments)
	document, err := json.Marshal(command)
	if err != nil {
		lab.T.Fatal(err)
	}
	ring := ""
	if client == reader {
		ring = keyring
	}
	r := harness.Decode[reply](lab.T, lab.Python(sendProgram, client, ring, string(document)))
	lab.T.Logf("%s sends %s: %+v", client, document, r)
	return r
}

// without returns the arguments except for one.
func without(arguments map[string]any, name string) map[string]any {
	rest := maps.Clone(arguments)
	delete(rest, name)
	return rest
}

// createPG creates a pool and returns one of its placement groups.
func createPG(lab *harness.Lab) string {
	lab.T.Helper()
	lab.Exec("ceph", "osd", "pool", "create", "tc-pool", "8")
	pg := harness.Decode[struct {
		ID string `json:"pgid"`
	}](lab.T, lab.Exec("ceph", "osd", "map", "tc-pool", "tc-object", "--format", "json")).ID
	if pg == "" {
		lab.T.Fatal("found no placement group of tc-pool")
	}
	return pg
}
