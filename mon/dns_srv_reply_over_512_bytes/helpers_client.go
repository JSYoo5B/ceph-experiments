package dns_srv_reply_over_512_bytes

import (
	"slices"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// result is what "ceph status" gave. Output has its messages too.
type result struct {
	ExitCode  int
	Output    string
	HasStatus bool
}

func (r result) connected() bool { return r.ExitCode == 0 && r.HasStatus }

// missing are the messages of a client without the address of a monitor. Which of them it
// prints depends on what is in the memory behind its buffer.
var missing = []string{"unable to get monitor info from DNS SRV", "cannot identify monitors to contact"}

// foundNoMonitor reports whether the client ended because an answered DNS query gave it no
// monitor.
func (r result) foundNoMonitor() bool {
	return r.ExitCode != 0 && !r.HasStatus && !r.queryFailed() &&
		slices.ContainsFunc(missing, func(message string) bool { return strings.Contains(r.Output, message) })
}

// queryFailed reports whether the DNS query of the client failed. The client then ends with
// the messages of missing too. A reply that is too long for the buffer does not count as a
// failure.
func (r result) queryFailed() bool { return strings.Contains(r.Output, "failed for service") }

// cephStatus runs "ceph status" with a configuration that has this option instead of the
// addresses of the monitors.
func cephStatus(lab *harness.Lab, option string) result {
	lab.T.Helper()
	// The client derives the name of its keyring from that of the file.
	const conf = "/tmp/ceph.conf"
	lab.Exec("sh", "-c", `grep -v 'mon[ _]host' /etc/ceph/ceph.conf > "$0"; printf '\n[global]\n%s\n' "$1" >> "$0"`, conf, option)
	name, want, _ := strings.Cut(option, " = ")
	if got := lab.Exec("ceph-conf", "--conf", conf, "--name", "client.admin", "--show-config-value", name); got != want {
		lab.T.Fatalf("condition not established: %s of the client is %q, want %q", name, got, want)
	}
	if strings.Contains(lab.Exec("cat", conf), "mon_host") {
		lab.T.Fatal("condition not established: the configuration still has the addresses of the monitors")
	}
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "ceph", "--conf", conf, "--connect-timeout", "30", "status", "--format", "json")
	if err != nil {
		lab.T.Fatal(err)
	}
	r := result{ExitCode: code, Output: string(out), HasStatus: strings.Contains(string(out), `"fsid"`)}
	lab.T.Logf("ceph status with %s: %+v", option, r)
	return r
}

func requireConnected(t *testing.T, r result) {
	t.Helper()
	if !r.connected() {
		t.Fatalf("control not established: a client with the short reply: %+v", r)
	}
}
