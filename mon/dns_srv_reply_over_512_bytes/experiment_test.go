package dns_srv_reply_over_512_bytes

import (
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const shortDomain = "tc-short.test"

// longDomain makes the name for the SRV records almost as long as the 253 characters that
// DNS allows. Not even one record then fits into 512 bytes.
var longDomain = strings.Repeat("x", 63) + "." + strings.Repeat("x", 63) + "." + strings.Repeat("x", 63) + "." + strings.Repeat("x", 33) + ".tc-long.test"

type domainCase struct {
	domain string
	// monitors is the number of SRV records in the domain.
	monitors int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestMonitorsFromDNS runs a client that has to find the monitors through SRV records.
func TestMonitorsFromDNS(t *testing.T) {
	// The cases share the cluster and the DNS server, because they only read from both.
	lab := harness.Start(t)
	startDNS(lab, map[string]int{shortDomain: 1, longDomain: 3})
	for name, c := range map[string]domainCase{
		"the reply fits into 512 bytes": {
			domain: shortDomain, monitors: 1,
			reproducesOnAffected: false,
		},
		"the first record ends behind 512 bytes": {
			domain: longDomain, monitors: 3,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testMonitorsFromDNS(lab.In(t), c) })
	}
}

func testMonitorsFromDNS(lab *harness.Lab, c domainCase) {
	// Given a DNS server with the records of the monitors in the domain. A query from the
	// container of the client gets the whole reply.
	reply := querySRV(lab, c.domain)
	requireRecords(lab.T, reply, c.monitors)
	if c.reproducesOnAffected {
		requireFirstRecordBehind(lab.T, reply, 512)
	} else {
		requireSizeUpTo(lab.T, reply, 512)
	}

	// When a client connects whose configuration has the domain and no address of a monitor.
	got := cephStatus(lab, "mon_dns_srv_name = ceph-mon_"+c.domain)

	// Then it connects. The defect is reproduced if it finds no monitor, because its buffer
	// for the reply has only 512 bytes.
	if !c.reproducesOnAffected {
		requireConnected(lab.T, got)
		return
	}
	switch {
	case got.foundNoMonitor():
		lab.Reproduced("the client finds no monitor in a DNS reply of more than 512 bytes")
	case got.connected() && !got.queryFailed():
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the client failed for another reason: %+v", got)
	}
}
