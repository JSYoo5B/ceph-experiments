package experiment

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
)

// RecordsName is the file with an experiment's Records, one JSON object per
// line. Records are only ever appended.
const RecordsName = "results.jsonl"

// Record is one passing run of an experiment: every condition and control
// held. Runs that fail say nothing about a defect and are not recorded.
type Record struct {
	// Time is when the run started, in UTC.
	Time string `json:"time"`
	// Version is empty for an image other than an official release.
	Version string `json:"version,omitempty"`
	Image   string `json:"image"`
	// Digest identifies the image that the name stood for. It is empty for
	// an image that no registry holds.
	Digest string `json:"digest,omitempty"`
	// Commit is the revision of this repository that ran.
	Commit  string `json:"commit"`
	Arch    string `json:"arch"`
	Kernel  string `json:"kernel"`
	Docker  string `json:"docker"`
	Seconds int    `json:"seconds"`

	Findings     []Finding     `json:"findings,omitempty"`
	Observations []Observation `json:"observations,omitempty"`
}

// Observation is a behaviour that can differ between versions without being
// the symptom of a known defect.
type Observation struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

const observationPrefix = "EXPERIMENT_OBSERVATION "

// Observe prints an observation for the record of the run. Like Report, call
// it only after the controls that it depends on held.
func Observe(t testing.TB, name, value string) {
	t.Helper()
	t.Log(Observation{name, value}.line())
}

func (o Observation) line() string {
	data, err := json.Marshal(o)
	if err != nil {
		panic(err) // Observation holds only strings.
	}
	return observationPrefix + string(data)
}

// ParseObservations reads the observations of a go test log in their order.
func ParseObservations(log string) ([]Observation, error) {
	var observations []Observation
	for line := range strings.Lines(log) {
		_, data, ok := strings.Cut(line, observationPrefix)
		if !ok {
			continue
		}
		var o Observation
		if err := json.Unmarshal([]byte(data), &o); err != nil {
			return nil, fmt.Errorf("observation line %q: %w", strings.TrimSpace(line), err)
		}
		observations = append(observations, o)
	}
	return observations, nil
}

// Append adds r to the records at path.
func (r Record) Append(path string) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = file.Write(append(data, '\n'))
	return errors.Join(err, file.Close())
}

// LoadRecords reads the records at path by time. No file means none.
func LoadRecords(path string) ([]Record, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var records []Record
	lines := bufio.NewScanner(file)
	lines.Buffer(nil, 1<<20)
	for n := 1; lines.Scan(); n++ {
		var r Record
		decoder := json.NewDecoder(strings.NewReader(lines.Text()))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&r); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, n, err)
		}
		records = append(records, r)
	}
	slices.SortStableFunc(records, func(a, b Record) int { return strings.Compare(a.Time, b.Time) })
	return records, lines.Err()
}
