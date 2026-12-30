package dns_srv_reply_over_512_bytes_test

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

//go:embed server.py
var server []byte

//go:embed query.py
var queryProgram string

// long is a domain with which a name for the SRV records has almost the 253 characters
// that DNS allows. Not even one record then fits into the buffer.
var long = strings.Repeat("x", 63) + "." + strings.Repeat("x", 63) + "." + strings.Repeat("x", 63) + "." + strings.Repeat("x", 33) + ".tc-long.test"

// TestLongSRVReply reports whether a client finds no monitor if the DNS reply with
// their names does not fit into 512 bytes.
func TestLongSRVReply(t *testing.T) {
	// Given a DNS server with two domains that name the monitors of the cluster. A
	// client without a monitor address connects through the one with a short reply.
	lab := harness.Start(t)
	startDNS(t, lab)
	if l := lookUp(t, lab, "tc-short.test"); l.Records != 1 || l.Size > limit {
		t.Fatalf("condition not established: the short reply: %+v", l)
	}
	if s := status(t, lab, "tc-short.test"); !s.connected() {
		t.Fatalf("control not established: a client with the short reply: %+v", s)
	}

	// When it uses the domain with a long reply, which the container gets whole.
	if l := lookUp(t, lab, long); l.Records != 3 || l.First <= limit {
		t.Fatalf("condition not established: the long reply: %+v", l)
	}
	s := status(t, lab, long)

	// Then an affected client finds no monitor, because its buffer is too small,
	// and a fixed one connects.
	lab.Report(judge(s))
}

// startDNS starts the DNS server in the client container and makes it the only one
// that the container asks.
func startDNS(t *testing.T, lab *harness.Lab) {
	t.Helper()
	mons := harness.Decode[struct {
		Mons []struct {
			Name      string `json:"name"`
			Addresses struct {
				Vector []struct {
					Type    string `json:"type"`
					Address string `json:"addr"`
				} `json:"addrvec"`
			} `json:"public_addrs"`
		} `json:"mons"`
	}](t, lab.Exec("ceph", "mon", "dump", "--format", "json")).Mons
	zone := struct {
		SRV map[string][]string `json:"srv"`
		A   map[string]string   `json:"a"`
	}{map[string][]string{}, map[string]string{}}
	for i, mon := range mons {
		for _, a := range mon.Addresses.Vector {
			address, isV2 := strings.CutSuffix(a.Address, ":3300")
			if a.Type != "v2" || !isV2 {
				continue
			}
			target := mon.Name + "-of-the-mons." + long
			zone.A[target] = address
			zone.SRV["_ceph-mon._tcp."+long] = append(zone.SRV["_ceph-mon._tcp."+long], target)
			if i == 0 {
				short := mon.Name + ".tc-short.test"
				zone.A[short] = address
				zone.SRV["_ceph-mon._tcp.tc-short.test"] = []string{short}
			}
		}
	}
	document, err := json.Marshal(zone)
	if err != nil {
		t.Fatal(err)
	}
	const program = "/tmp/server.py"
	if err := lab.Client.CopyToContainer(lab.Ctx, server, program, 0o644); err != nil {
		t.Fatal(err)
	}
	lab.Exec("sh", "-c", `nohup python3 "$0" "$1" >/tmp/server.out 2>&1 &`, program, string(document))
	// Docker mounts this file, so it is written in place.
	lab.Exec("sh", "-c", "echo nameserver 127.0.0.1 > /etc/resolv.conf")
	_, err = harness.Poll(lab.Ctx, 30*time.Second, 15*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "python3", "-c", queryProgram, "_ceph-mon._tcp.tc-short.test")
		return string(out), code == 0, err
	})
	if err != nil {
		t.Fatalf("condition not established: the DNS server: %v: %s", err, lab.Exec("cat", "/tmp/server.out"))
	}
}

// lookUp asks for the SRV records of the monitors in a domain.
func lookUp(t *testing.T, lab *harness.Lab, domain string) lookup {
	t.Helper()
	l := harness.Decode[lookup](t, lab.Python(queryProgram, "_ceph-mon._tcp."+domain))
	t.Logf("%s: %+v", domain, l)
	return l
}

// status runs "ceph status" with a configuration that has a DNS name instead of
// the addresses of the monitors.
func status(t *testing.T, lab *harness.Lab, domain string) result {
	t.Helper()
	// The client derives the name of its keyring from that of the file.
	const conf = "/tmp/ceph.conf"
	lab.Exec("sh", "-c", fmt.Sprintf(`grep -v 'mon[ _]host' /etc/ceph/ceph.conf > %s; printf '\n[global]\nmon_dns_srv_name = ceph-mon_%s\n' >> %s`, conf, domain, conf))
	if name := strings.TrimSpace(lab.Exec("ceph-conf", "--conf", conf, "--name", "client.admin", "--show-config-value", "mon_dns_srv_name")); name != "ceph-mon_"+domain {
		t.Fatalf("condition not established: the service name of the client is %q", name)
	}
	if strings.Contains(lab.Exec("cat", conf), "mon_host") {
		t.Fatal("condition not established: the configuration still has the addresses of the monitors")
	}
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "ceph", "--conf", conf, "--connect-timeout", "30", "status", "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	r := result{ExitCode: code, Output: string(out), HasStatus: strings.Contains(string(out), `"fsid"`)}
	t.Logf("ceph status through %s: %+v", domain, r)
	return r
}
