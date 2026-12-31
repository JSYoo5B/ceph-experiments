package blocklist_entry_keeps_first_expiry

import (
	"strconv"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// expiries has the expiry times of the entries of the blocklist by their address.
type expiries map[string]string

// find returns the expiry time of an address or a range such as 192.0.2.0/24. The OSD map has
// "192.0.2.1:0/0" for an address, and "cidr:192.0.2.0:0/24" for a range.
func (e expiries) find(target string) (time.Time, bool) {
	key := target + ":0/0"
	if address, bits, isRange := strings.Cut(target, "/"); isRange {
		key = "cidr:" + address + ":0/" + bits
	}
	until, found := e[key]
	if !found {
		return time.Time{}, false
	}
	at, err := time.Parse("2006-01-02T15:04:05.999999-0700", until)
	return at, err == nil
}

// command returns the arguments of a command for a single address or for a range.
func command(action, target string) []string {
	if strings.Contains(target, "/") {
		return []string{"ceph", "osd", "blocklist", "range", action, target}
	}
	return []string{"ceph", "osd", "blocklist", action, target}
}

// add adds the address or the range for this time and returns when the entry then ends.
func add(lab *harness.Lab, target string, duration time.Duration) time.Time {
	lab.T.Helper()
	lab.Exec(append(command("add", target), strconv.Itoa(int(duration.Seconds())))...)
	dump := harness.Decode[struct {
		Addresses expiries `json:"blocklist"`
		Ranges    expiries `json:"range_blocklist"`
	}](lab.T, lab.Exec("ceph", "osd", "dump", "--format", "json"))
	entries := dump.Addresses
	if strings.Contains(target, "/") {
		entries = dump.Ranges
	}
	until, found := entries.find(target)
	if !found {
		lab.T.Fatalf("found no entry with an expiry time for %s: %+v", target, dump)
	}
	lab.T.Logf("%s added for %s: until %s", target, duration, until.Format(time.RFC3339))
	return until
}

func remove(lab *harness.Lab, target string) {
	lab.T.Helper()
	lab.Exec(command("rm", target)...)
}

// moved tells whether the expiry time follows a change of the duration. The commands of a
// test run within a minute.
func moved(first, second time.Time, change time.Duration) bool {
	return (second.Sub(first) - change).Abs() < time.Minute
}
