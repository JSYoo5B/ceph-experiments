// Package experiment is the contract between an experiment and its runner:
// the image a run uses, the result line it prints and experiment.json, which
// relates its defects to tracker numbers and Ceph versions.
package experiment

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// ImageEnv names the environment variable that selects the Ceph image of a
// native run.
const ImageEnv = "EXPERIMENT_IMAGE"

// Result is what an experiment observed on one image.
type Result string

const (
	// Reproduced means the documented symptom occurred.
	Reproduced Result = "REPRODUCED"
	// NotReproduced means every condition held and the symptom did not occur.
	NotReproduced Result = "NOT_REPRODUCED"
)

// Image returns the Ceph image that every container of the experiment under
// test runs. Without one the test is skipped, so go test ./... needs no Docker.
func Image(t testing.TB) string {
	t.Helper()
	image := os.Getenv(ImageEnv)
	if image == "" {
		t.Skipf("native experiment: set %s or use go run ./cmd/experiment", ImageEnv)
	}
	return image
}

// Finding is the result of one defect on one image.
type Finding struct {
	// Defect is the name in experiment.json, empty when it has none.
	Defect string `json:"defect,omitempty"`
	// Variant is the setup that the experiment ran in when it has several.
	Variant  string   `json:"variant,omitempty"`
	Result   Result   `json:"result"`
	Image    string   `json:"image,omitempty"`
	Symptoms []string `json:"symptoms,omitempty"`
}

// Report prints the result of a defect: Reproduced when symptoms were observed
// and NotReproduced when there are none. The defect is its name in
// experiment.json, or empty when the experiment has a single unnamed one. It
// never fails the test, because which result is right depends on the image.
// Call it only after every setup step, trigger and control held.
func Report(t testing.TB, image, defect string, symptoms []string) {
	t.Helper()
	ReportVariant(t, image, defect, "", symptoms)
}

// ReportVariant is Report for one of the variants in experiment.json.
func ReportVariant(t testing.TB, image, defect, variant string, symptoms []string) {
	t.Helper()
	f := Finding{Defect: defect, Variant: variant, Result: NotReproduced, Image: image, Symptoms: symptoms}
	if len(symptoms) > 0 {
		f.Result = Reproduced
	}
	t.Log(f.line())
}

const linePrefix = "EXPERIMENT_RESULT "

func (f Finding) line() string {
	data, err := json.Marshal(f)
	if err != nil {
		panic(err) // Finding holds only strings.
	}
	return linePrefix + string(data)
}

// key identifies a finding within one run.
func (f Finding) key() string { return join(f.Defect, f.Variant) }

func join(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), "/")
}

// ParseFindings reads the result lines of a go test log, in the order of their
// defect and variant. Two lines about one of them that disagree are an error.
func ParseFindings(log string) ([]Finding, error) {
	found := map[string]Finding{}
	for line := range strings.Lines(log) {
		_, data, ok := strings.Cut(line, linePrefix)
		if !ok {
			continue
		}
		var f Finding
		if err := json.Unmarshal([]byte(data), &f); err != nil {
			return nil, fmt.Errorf("result line %q: %w", strings.TrimSpace(line), err)
		}
		if earlier, ok := found[f.key()]; ok && earlier.Result != f.Result {
			return nil, fmt.Errorf("%q: printed both %s and %s", f.key(), earlier.Result, f.Result)
		}
		found[f.key()] = f
	}
	var findings []Finding
	for _, key := range slices.Sorted(maps.Keys(found)) {
		findings = append(findings, found[key])
	}
	return findings, nil
}
