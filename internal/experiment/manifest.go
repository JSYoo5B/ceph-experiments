package experiment

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"time"
)

// Status says what a version is to a defect.
type Status string

const (
	// Before is a version from before the defect was introduced.
	Before Status = "before"
	// Affected is a version that has the defect.
	Affected Status = "affected"
	// Fixed is a version that contains the correction.
	Fixed Status = "fixed"
)

// Statuses are the statuses in the order of the versions.
var Statuses = []Status{Before, Affected, Fixed}

// Kind says what an experiment is for.
type Kind string

const (
	// KindDefect is an experiment that decides whether a version has a
	// defect. It knows the correct behaviour.
	KindDefect Kind = "defect"
	// KindObservation is an experiment that records how a version behaves.
	// No version is wrong for behaving differently.
	KindObservation Kind = "observation"
)

// Kinds are all kinds.
var Kinds = []Kind{KindDefect, KindObservation}

// Manifest is an experiment.json. It has either Defects or Observe.
type Manifest struct {
	Title string `json:"title"`
	// Timeout bounds go test for one version, including cleanup.
	Timeout string `json:"timeout"`
	// Variants are the setups that each decide every defect, such as the
	// bridge and the host network.
	Variants []string `json:"variants,omitempty"`
	Defects  []Defect `json:"defects,omitempty"`
	// Observe lists the versions of an observation.
	Observe []string `json:"observe,omitempty"`
	// Refs are the tracker entries of an observation.
	Refs []Ref `json:"refs,omitempty"`
}

// Defect is one defect that the experiment decides on its own.
type Defect struct {
	// Name and Title are empty when the experiment has a single defect.
	Name  string `json:"name,omitempty"`
	Title string `json:"title,omitempty"`
	Refs  []Ref  `json:"refs,omitempty"`
	// Untracked says why no Ref reports the defect itself.
	Untracked string `json:"untracked,omitempty"`
	// Optional says why a passing run may leave the defect undecided.
	Optional string `json:"optional,omitempty"`
	// Versions gives the status of each version that was run. A version that
	// is not listed is unknown, not unaffected.
	Versions map[string]Status `json:"versions"`
	// Unavailable gives the reason for each of before, affected and fixed
	// that has no version, such as a defect that no release corrects.
	Unavailable map[Status]string `json:"unavailable,omitempty"`
}

// Ref is an entry of the Ceph tracker. One defect can have several, for example
// one for each backport, and one entry can cover several defects.
type Ref struct {
	Tracker int `json:"tracker"`
	// Relation is empty for the report of the defect itself.
	Relation string `json:"relation,omitempty"`
	// Release is the series that a backport is for.
	Release string `json:"release,omitempty"`
}

var relations = []string{"", "duplicate", "backport", "introduced-by", "related"}

var (
	namePattern    = regexp.MustCompile(`^[a-z0-9]+([_-][a-z0-9]+)*$`)
	versionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
)

// Kind returns what the experiment is for.
func (m Manifest) Kind() Kind {
	if len(m.Observe) > 0 {
		return KindObservation
	}
	return KindDefect
}

// Load reads and validates the manifest at path.
func Load(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("%s: %w", path, err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return Manifest{}, fmt.Errorf("%s: data after the manifest", path)
	}
	if err := m.validate(); err != nil {
		return Manifest{}, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

func (m Manifest) validate() error {
	if m.Title == "" {
		return errors.New("no title")
	}
	if d, err := time.ParseDuration(m.Timeout); err != nil || d <= 0 {
		return fmt.Errorf("timeout %q is not a positive duration", m.Timeout)
	}
	if (len(m.Defects) > 0) == (len(m.Observe) > 0) {
		return errors.New("want either defects or observe")
	}
	if len(m.Defects) > 0 && len(m.Refs) > 0 {
		return errors.New("refs belong to a defect")
	}
	if err := validateRefs(m.Refs); err != nil {
		return err
	}
	for i, version := range m.Observe {
		if !versionPattern.MatchString(version) || slices.Contains(m.Observe[:i], version) {
			return fmt.Errorf("version %q is malformed or repeated", version)
		}
	}
	for i, variant := range m.Variants {
		if !namePattern.MatchString(variant) || slices.Contains(m.Variants[:i], variant) {
			return fmt.Errorf("variant %q is malformed or repeated", variant)
		}
	}
	names := map[string]bool{}
	for _, d := range m.Defects {
		if names[d.Name] {
			return fmt.Errorf("defect %q is repeated", d.Name)
		}
		names[d.Name] = true
		if len(m.Defects) > 1 && (!namePattern.MatchString(d.Name) || d.Title == "") {
			return fmt.Errorf("defect %q needs a name and a title among several", d.Name)
		}
		if err := d.validate(); err != nil {
			return fmt.Errorf("defect %q: %w", d.Name, err)
		}
	}
	return nil
}

func (d Defect) validate() error {
	if err := validateRefs(d.Refs); err != nil {
		return err
	}
	reported := slices.ContainsFunc(d.Refs, func(r Ref) bool { return r.Relation == "" })
	if reported == (d.Untracked != "") {
		return errors.New("want either a ref that reports the defect or the untracked reason")
	}
	has := map[Status]bool{}
	for version, status := range d.Versions {
		if !versionPattern.MatchString(version) {
			return fmt.Errorf("malformed version %q", version)
		}
		if !slices.Contains(Statuses, status) {
			return fmt.Errorf("%s: unknown status %q", version, status)
		}
		has[status] = true
	}
	for status, reason := range d.Unavailable {
		if !slices.Contains(Statuses, status) || reason == "" {
			return fmt.Errorf("unavailable %q needs a status and a reason", status)
		}
		if has[status] {
			return fmt.Errorf("status %s has a version and is also unavailable", status)
		}
	}
	for _, status := range Statuses {
		if !has[status] && d.Unavailable[status] == "" {
			return fmt.Errorf("status %s has neither a version nor an unavailable reason", status)
		}
	}
	return nil
}

func validateRefs(refs []Ref) error {
	seen := map[int]bool{}
	for _, ref := range refs {
		if ref.Tracker <= 0 || seen[ref.Tracker] {
			return fmt.Errorf("tracker %d is invalid or repeated", ref.Tracker)
		}
		seen[ref.Tracker] = true
		if !slices.Contains(relations, ref.Relation) {
			return fmt.Errorf("tracker %d: unknown relation %q", ref.Tracker, ref.Relation)
		}
		if ref.Relation == "backport" && ref.Release == "" {
			return fmt.Errorf("tracker %d: a backport needs its release", ref.Tracker)
		}
	}
	return nil
}
