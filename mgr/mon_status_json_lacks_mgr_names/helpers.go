package mon_status_json_lacks_mgr_names

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// managers has the names of the active manager and of the standbys, sorted, whether the
// active one has a time, and the number of standbys.
type managers struct {
	Active   string
	Since    bool
	Standbys []string
	Count    int
}

func (m managers) equal(o managers) bool {
	return m.Active == o.Active && m.Since == o.Since && slices.Equal(m.Standbys, o.Standbys) && m.Count == o.Count
}

var plainLine = regexp.MustCompile(`(?m)^\s*mgr: ([^\s(]+)\(active, since [^)]+\), standbys: (.+)$`)

// parsePlain reads the line about the managers in the plain status. It has no number, so
// Count is the number of names.
func parsePlain(output string) (managers, error) {
	match := plainLine.FindStringSubmatch(output)
	if match == nil {
		return managers{}, fmt.Errorf("no line with an active manager and standbys: %s", output)
	}
	standbys := strings.Split(strings.TrimSpace(match[2]), ", ")
	slices.Sort(standbys)
	return managers{match[1], true, standbys, len(standbys)}, nil
}

// parseJSON reads the map of the managers in the status as JSON.
func parseJSON(output string) (managers, error) {
	var status struct {
		Map *struct {
			Active   string   `json:"active_name"`
			Since    string   `json:"active_since"`
			Count    int      `json:"num_standbys"`
			Standbys []string `json:"standbys"`
		} `json:"mgrmap"`
	}
	if err := json.Unmarshal([]byte(output), &status); err != nil {
		return managers{}, err
	}
	if status.Map == nil {
		return managers{}, fmt.Errorf("no mgrmap: %s", output)
	}
	m := status.Map
	slices.Sort(m.Standbys)
	return managers{m.Active, m.Since != "", m.Standbys, m.Count}, nil
}

// parseXML reads the same from the status as XML.
func parseXML(output string) (managers, error) {
	type mgrMap struct {
		Active   string   `xml:"active_name"`
		Since    string   `xml:"active_since"`
		Count    int      `xml:"num_standbys"`
		Standbys []string `xml:"standbys>name"`
	}
	decoder := xml.NewDecoder(strings.NewReader(output))
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return managers{}, fmt.Errorf("no mgrmap: %s", output)
		}
		if err != nil {
			return managers{}, err
		}
		if start, ok := token.(xml.StartElement); ok && start.Name.Local == "mgrmap" {
			var m mgrMap
			if err := decoder.DecodeElement(&m, &start); err != nil {
				return managers{}, err
			}
			slices.Sort(m.Standbys)
			return managers{m.Active, m.Since != "", m.Standbys, m.Count}, nil
		}
	}
}

// startManager starts a manager in the client container. It goes to the background.
func startManager(lab *harness.Lab, name string) {
	lab.T.Helper()
	lab.Exec("sh", "-ec", `mkdir -p "/var/lib/ceph/mgr/ceph-$1"
ceph auth get-or-create "mgr.$1" mon 'allow profile mgr' osd 'allow *' mds 'allow *' -o "/var/lib/ceph/mgr/ceph-$1/keyring" >/dev/null
ceph-mgr -i "$1" </dev/null >/dev/null 2>&1`, "sh", name)
}

// waitManagers waits until ceph mgr dump has exactly these standbys and an active manager.
func waitManagers(lab *harness.Lab, standbys ...string) managers {
	lab.T.Helper()
	type mgrMap struct {
		Active   string `json:"active_name"`
		Change   string `json:"active_change"`
		Standbys []struct {
			Name string `json:"name"`
		} `json:"standbys"`
	}
	last, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(context.Context) (managers, bool, error) {
		m := harness.Decode[mgrMap](lab.T, lab.Exec("ceph", "mgr", "dump", "--format", "json"))
		got := managers{Active: m.Active, Since: m.Change != "", Count: len(m.Standbys)}
		for _, d := range m.Standbys {
			got.Standbys = append(got.Standbys, d.Name)
		}
		slices.Sort(got.Standbys)
		return got, got.Active != "" && slices.Equal(got.Standbys, standbys), nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the managers are %+v: %v", last.Value, err)
	}
	return last.Value
}

func requireSame(t *testing.T, got, want managers) {
	t.Helper()
	if !got.equal(want) {
		t.Fatalf("control not established: the plain status has %+v, ceph mgr dump %+v", got, want)
	}
}
