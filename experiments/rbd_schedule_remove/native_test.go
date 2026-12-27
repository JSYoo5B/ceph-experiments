package rbd_schedule_remove_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

func TestDiscoveryTrashScheduleBoundary(t *testing.T) {
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	client := harness.NewRBDAdminClient(t, ctx, image, 1)
	harness.ExecOutput(t, ctx, client, "ceph", "mgr", "module", "enable", "rbd_support")
	out := harness.ExecOutput(t, ctx, client, "python3", "-c", probe)
	t.Log(out)
	var results map[string][]int
	if err := json.Unmarshal([]byte(out), &results); err != nil {
		t.Fatal(err)
	}
	symptoms, err := judge(results)
	if err != nil {
		t.Fatal(err)
	}
	experiment.Report(t, "rbd_schedule_remove", image, symptoms)
}

// Both handlers use the same parser. Require all four empty-policy
// calls to agree so a partial change cannot pass a boundary check.
func judge(results map[string][]int) ([]string, error) {
	var symptoms []string
	for _, handler := range []string{"trash purge", "mirror snapshot"} {
		codes := results[handler]
		if len(codes) != 4 || codes[2] != 22 || codes[3] != 22 {
			return nil, fmt.Errorf("%s: incomplete results or populated policy did not return EINVAL: %v", handler, codes)
		}
		for i, arg := range []string{"interval", "start time"} {
			switch codes[i] {
			case 0:
				symptoms = append(symptoms, handler+" accepted invalid "+arg+" without a policy")
			case 22:
			default:
				return nil, fmt.Errorf("%s: unexpected empty-policy %s exit %d", handler, arg, codes[i])
			}
		}
	}
	if len(symptoms) != 0 && len(symptoms) != 4 {
		return nil, fmt.Errorf("inconsistent empty-policy results: %v", results)
	}
	return symptoms, nil
}

const probe = `import json
import subprocess


def check_handler(handler):
    base = ["rbd"] + handler.split() + ["schedule"]

    def run(*args, check=True):
        return subprocess.run(base + list(args), capture_output=True, text=True,
                              timeout=30, check=check)

    def listing():
        return json.loads(run("ls", "-R", "--format", "json").stdout)

    codes = []

    def malformed(expected):
        for args in (["dummy"], ["1d", "dummy"]):
            result = run("remove", *args, check=False)
            codes.append(result.returncode)
            if listing() != expected:
                raise RuntimeError((handler, args, "policy changed", result))

    if listing() != []:
        raise RuntimeError((handler, "expected empty policy"))
    malformed([])
    run("add", "2d")
    try:
        present = listing()
        if not isinstance(present, list) or len(present) != 1:
            raise RuntimeError((handler, present))
        malformed(present)
    finally:
        run("remove", "2d")
    if listing() != []:
        raise RuntimeError((handler, "policy not restored"))
    return codes


print(json.dumps({h: check_handler(h) for h in ("trash purge", "mirror snapshot")}))
`
