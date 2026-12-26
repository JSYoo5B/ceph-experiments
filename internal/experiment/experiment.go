// Package experiment is the contract between an experiment and its runner:
// the image a run uses, the result line it prints and the versions.json
// manifest that says which result each Ceph version must give.
package experiment

import (
	"fmt"
	"os"
	"regexp"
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

// Report prints the result line of the defect name: Reproduced when symptoms
// were observed and NotReproduced when there are none. It never fails the
// test, because which result is right depends on the image. Call it only after
// every setup step, trigger and control held.
func Report(t testing.TB, name, image string, symptoms []string) {
	t.Helper()
	result := NotReproduced
	if len(symptoms) > 0 {
		result = Reproduced
	}
	t.Log(resultLine(name, image, result, symptoms))
}

func resultLine(name, image string, result Result, symptoms []string) string {
	return fmt.Sprintf("EXPERIMENT_RESULT case=%s result=%s image=%s symptoms=%q", name, result, image, symptoms)
}

var resultPattern = regexp.MustCompile(`EXPERIMENT_RESULT case=(\S+) result=(REPRODUCED|NOT_REPRODUCED) `)

// ParseResults reads the result lines of a go test log by defect name. Two
// lines that disagree about one defect are an error.
func ParseResults(log string) (map[string]Result, error) {
	results := map[string]Result{}
	for line := range strings.Lines(log) {
		match := resultPattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		name, result := match[1], Result(match[2])
		if earlier, ok := results[name]; ok && earlier != result {
			return nil, fmt.Errorf("%s: printed both %s and %s", name, earlier, result)
		}
		results[name] = result
	}
	return results, nil
}
