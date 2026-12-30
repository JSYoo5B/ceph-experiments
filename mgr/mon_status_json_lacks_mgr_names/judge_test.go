package mon_status_json_lacks_mgr_names_test

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// managers has the names of the active and the standby managers, and whether the active one
// has a time.
type managers struct {
	Active   string
	Since    bool
	Standbys []string
}

func (m managers) equal(other managers) bool {
	return m.Active == other.Active && m.Since == other.Since && slices.Equal(m.Standbys, other.Standbys)
}

func (m managers) empty() bool { return m.equal(managers{}) }

var plainLine = regexp.MustCompile(`(?m)^\s*mgr: ([^\s(]+)\(active, since [^)]+\), standbys: (.+)$`)

// parsePlain reads the line about the managers in the plain status.
func parsePlain(output string) (managers, error) {
	match := plainLine.FindStringSubmatch(output)
	if match == nil {
		return managers{}, fmt.Errorf("no line with an active manager and standbys: %s", output)
	}
	standbys := strings.Split(strings.TrimSpace(match[2]), ", ")
	slices.Sort(standbys)
	return managers{match[1], true, standbys}, nil
}

// structured is the part of the status about the managers. Count is the number of standbys,
// which all versions have.
type structured struct {
	managers
	Count int
}

// parseJSON reads the map of the managers in the status as JSON.
func parseJSON(output string) (structured, error) {
	var status struct {
		Map *struct {
			Active   string   `json:"active_name"`
			Since    string   `json:"active_since"`
			Count    int      `json:"num_standbys"`
			Standbys []string `json:"standbys"`
		} `json:"mgrmap"`
	}
	if err := json.Unmarshal([]byte(output), &status); err != nil {
		return structured{}, err
	}
	if status.Map == nil {
		return structured{}, fmt.Errorf("no mgrmap: %s", output)
	}
	m := status.Map
	slices.Sort(m.Standbys)
	return structured{managers{m.Active, m.Since != "", m.Standbys}, m.Count}, nil
}

// parseXML reads the same from the status as XML.
func parseXML(output string) (structured, error) {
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
			return structured{}, fmt.Errorf("no mgrmap: %s", output)
		}
		if err != nil {
			return structured{}, err
		}
		if start, ok := token.(xml.StartElement); ok && start.Name.Local == "mgrmap" {
			var m mgrMap
			if err := decoder.DecodeElement(&m, &start); err != nil {
				return structured{}, err
			}
			slices.Sort(m.Standbys)
			return structured{managers{m.Active, m.Since != "", m.Standbys}, m.Count}, nil
		}
	}
}

// judge returns the symptom that no format has a name or a time. Without it all formats must
// have the facts of the plain status.
func judge(plain managers, formats map[string]structured) ([]string, error) {
	lacking := 0
	for name, s := range formats {
		switch {
		case s.Count != len(plain.Standbys):
			return nil, fmt.Errorf("%s has %d standbys, the plain status %d", name, s.Count, len(plain.Standbys))
		case s.empty():
			lacking++
		case !s.equal(plain):
			return nil, fmt.Errorf("%s has %+v, the plain status %+v", name, s.managers, plain)
		}
	}
	switch {
	case len(formats) == 0 || lacking != 0 && lacking != len(formats):
		return nil, fmt.Errorf("%d of %d formats lack the names", lacking, len(formats))
	case lacking > 0:
		return []string{fmt.Sprintf("the status as %s has the number of standby managers, but no name and no time", strings.Join(slices.Sorted(maps.Keys(formats)), ", "))}, nil
	}
	return nil, nil
}
