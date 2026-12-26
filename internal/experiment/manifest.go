package experiment

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"time"
)

// Role says what a version stands for in the comparison.
type Role string

const (
	// Before is a version from before the defect was introduced.
	Before Role = "before"
	// Affected is a version that has the defect.
	Affected Role = "affected"
	// Fixed is a version that contains the correction.
	Fixed Role = "fixed"
	// Observe is a version of an experiment that records behaviour without
	// a known defect. Its test asserts the behaviour and prints no result.
	Observe Role = "observe"
)

// Manifest is an experiment's versions.json.
type Manifest struct {
	// Timeout bounds go test for one run, including cleanup.
	Timeout string `json:"timeout"`
	Runs    []Run  `json:"runs"`
	// Unavailable gives the reason for each of before, affected and fixed
	// that has no run, such as a defect that no release corrects.
	Unavailable map[Role]string `json:"unavailable,omitempty"`
}

// Run is one version and the result it must give.
type Run struct {
	Role  Role   `json:"role"`
	Image string `json:"image"`
	// Want is the required result of each defect by name. A defect that the
	// run prints but Want omits is shown and not judged.
	Want map[string]Result `json:"want,omitempty"`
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
	if d, err := time.ParseDuration(m.Timeout); err != nil || d <= 0 {
		return fmt.Errorf("timeout %q is not a positive duration", m.Timeout)
	}
	if len(m.Runs) == 0 {
		return errors.New("no runs")
	}
	roles := map[Role]bool{}
	images := map[string]bool{}
	for _, run := range m.Runs {
		if run.Image == "" || images[run.Image] {
			return fmt.Errorf("image %q is empty or repeated", run.Image)
		}
		images[run.Image] = true
		roles[run.Role] = true
		if err := run.validate(); err != nil {
			return fmt.Errorf("%s: %w", run.Image, err)
		}
	}
	comparison := []Role{Before, Affected, Fixed}
	for role, reason := range m.Unavailable {
		if !slices.Contains(comparison, role) || reason == "" {
			return fmt.Errorf("unavailable %q needs a comparison role and a reason", role)
		}
		if roles[role] {
			return fmt.Errorf("role %s has a run and is also unavailable", role)
		}
	}
	if roles[Observe] {
		if len(roles) > 1 || len(m.Unavailable) > 0 {
			return errors.New("observe does not mix with a defect comparison")
		}
		return nil
	}
	for _, role := range comparison {
		if !roles[role] && m.Unavailable[role] == "" {
			return fmt.Errorf("role %s has neither a run nor an unavailable reason", role)
		}
	}
	return nil
}

func (r Run) validate() error {
	if r.Role == Observe {
		if len(r.Want) > 0 {
			return errors.New("an observe run takes no want")
		}
		return nil
	}
	if !slices.Contains([]Role{Before, Affected, Fixed}, r.Role) {
		return fmt.Errorf("unknown role %q", r.Role)
	}
	if len(r.Want) == 0 {
		return errors.New("no want")
	}
	reproduced := false
	for name, want := range r.Want {
		if want != Reproduced && want != NotReproduced {
			return fmt.Errorf("%s: unknown result %q", name, want)
		}
		reproduced = reproduced || want == Reproduced
	}
	if r.Role == Affected && !reproduced {
		return errors.New("an affected run reproduces nothing")
	}
	return nil
}

// Check returns why results do not meet the run's Want, in name order.
func (r Run) Check(results map[string]Result) []string {
	var reasons []string
	for _, name := range slices.Sorted(maps.Keys(r.Want)) {
		got, ok := results[name]
		switch {
		case !ok:
			reasons = append(reasons, fmt.Sprintf("%s: no result, want %s", name, r.Want[name]))
		case got != r.Want[name]:
			reasons = append(reasons, fmt.Sprintf("%s: %s, want %s", name, got, r.Want[name]))
		}
	}
	return reasons
}
