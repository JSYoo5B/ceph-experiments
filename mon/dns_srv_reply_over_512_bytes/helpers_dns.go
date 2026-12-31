package dns_srv_reply_over_512_bytes

import (
	"context"
	_ "embed"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

var (
	// serveProgram is a DNS server for the zone in its argument. It truncates a long reply
	// over UDP, so that the client asks again over TCP.
	//
	//go:embed serve_dns_zone.py
	serveProgram []byte
	// queryProgram asks this server without the resolver of Ceph and measures the reply.
	//
	//go:embed query_srv_records.py
	queryProgram string
)

// reply is a DNS reply. First is the offset at which its first record ends.
type reply struct {
	Size    int `json:"size"`
	Records int `json:"records"`
	First   int `json:"first"`
}

// startDNS starts a DNS server in the client container and makes it the only one that the
// container asks. Each domain has the SRV records of this number of monitors.
func startDNS(lab *harness.Lab, domains map[string]int) {
	lab.T.Helper()
	zone := struct {
		SRV map[string][]string `json:"srv"`
		A   map[string]string   `json:"a"`
	}{map[string][]string{}, map[string]string{}}
	for name, address := range monitorAddresses(lab) {
		for domain, monitors := range domains {
			service := "_ceph-mon._tcp." + domain
			if len(zone.SRV[service]) == monitors {
				continue
			}
			target := name + "-of-the-mons." + domain
			zone.A[target] = address
			zone.SRV[service] = append(zone.SRV[service], target)
		}
	}
	document, err := json.Marshal(zone)
	if err != nil {
		lab.T.Fatal(err)
	}
	const program = "/tmp/serve_dns_zone.py"
	if err := lab.Client.CopyToContainer(lab.Ctx, serveProgram, program, 0o644); err != nil {
		lab.T.Fatal(err)
	}
	lab.Exec("sh", "-c", `nohup python3 "$0" "$1" >/tmp/server.out 2>&1 &`, program, string(document))
	// Docker mounts this file, so it is written in place.
	lab.Exec("sh", "-c", "echo nameserver 127.0.0.1 > /etc/resolv.conf")
	_, err = harness.Poll(lab.Ctx, 30*time.Second, 15*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "python3", "-c", queryProgram, "_ceph-mon._tcp."+shortDomain)
		return string(out), code == 0, err
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the DNS server: %v: %s", err, lab.Exec("cat", "/tmp/server.out"))
	}
}

// monitorAddresses returns the IP address of each monitor by its name. The SRV records have
// the default port of msgr2, 3300, so a monitor needs it.
func monitorAddresses(lab *harness.Lab) map[string]string {
	lab.T.Helper()
	addresses := map[string]string{}
	for _, mon := range harness.Decode[struct {
		Mons []struct {
			Name      string `json:"name"`
			Addresses struct {
				Vector []struct {
					Type    string `json:"type"`
					Address string `json:"addr"`
				} `json:"addrvec"`
			} `json:"public_addrs"`
		} `json:"mons"`
	}](lab.T, lab.Exec("ceph", "mon", "dump", "--format", "json")).Mons {
		for _, a := range mon.Addresses.Vector {
			if address, ok := strings.CutSuffix(a.Address, ":3300"); ok && a.Type == "v2" {
				addresses[mon.Name] = address
			}
		}
	}
	return addresses
}

// querySRV asks for the SRV records of the monitors in a domain.
func querySRV(lab *harness.Lab, domain string) reply {
	lab.T.Helper()
	r := harness.Decode[reply](lab.T, lab.Python(queryProgram, "_ceph-mon._tcp."+domain))
	lab.T.Logf("%s: %+v", domain, r)
	return r
}

func requireRecords(t *testing.T, r reply, want int) {
	t.Helper()
	if r.Records != want {
		t.Fatalf("condition not established: the reply has %d records, want %d", r.Records, want)
	}
}

func requireSizeUpTo(t *testing.T, r reply, limit int) {
	t.Helper()
	if r.Size > limit {
		t.Fatalf("condition not established: the reply has more than %d bytes: %+v", limit, r)
	}
}

func requireFirstRecordBehind(t *testing.T, r reply, limit int) {
	t.Helper()
	if r.First <= limit {
		t.Fatalf("condition not established: the first record ends within %d bytes: %+v", limit, r)
	}
}
