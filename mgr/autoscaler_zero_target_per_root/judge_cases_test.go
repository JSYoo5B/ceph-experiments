package autoscaler_zero_target_per_root_test

import (
	"slices"
	"testing"
)

func TestParseStatus(t *testing.T) {
	got, err := parseStatus(0, `[{"pool_name":"tc-class"},{"pool_name":".mgr"}]`)
	if err != nil || got.Exit != 0 || !slices.Equal(got.Pools, []string{".mgr", "tc-class"}) {
		t.Errorf("got %+v, %v", got, err)
	}
	if got, err := parseStatus(22, "Error EINVAL: x"); err != nil || got.Exit != 22 || got.Error != "Error EINVAL: x" {
		t.Errorf("got %+v, %v", got, err)
	}
	if got, err := parseStatus(0, "x"); err == nil {
		t.Errorf("got %+v", got)
	}
}

func TestModuleErrors(t *testing.T) {
	for document, want := range map[string][]string{
		`{"status":"HEALTH_OK","checks":{}}`: nil,
		`{"status":"HEALTH_ERR","checks":{"MGR_MODULE_ERROR":{"detail":[{"message":"Module 'pg_autoscaler' has failed: x"},{"message":"Module 'devicehealth' has failed: y"}]}}}`: {"Module 'pg_autoscaler' has failed: x"},
	} {
		if got, err := moduleErrors(document); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: got %q, %v", document, got, err)
		}
	}
	for _, document := range []string{`{}`, `x`} {
		if got, err := moduleErrors(document); err == nil {
			t.Errorf("%s: got %q", document, got)
		}
	}
}

func TestJudge(t *testing.T) {
	works := status{Pools: []string{"tc-class", "tc-default"}}
	const answer = "Error EIO: Module 'pg_autoscaler' has experienced an error and cannot handle commands: "
	refuses := status{Exit: 5, Error: answer + "float division by zero"}
	stopped := []string{"Module 'pg_autoscaler' has failed: float division by zero"}
	for name, c := range map[string]struct {
		o                     observation
		reproduced, wantError bool
	}{
		"the module has stopped":      {observation{refuses, stopped}, true, false},
		"both work":                   {observation{works, nil}, false, false},
		"only the command fails":      {observation{refuses, nil}, false, true},
		"only the module fails":       {observation{works, stopped}, false, true},
		"another error":               {observation{status{Exit: 5, Error: answer + "KeyError"}, stopped}, false, true},
		"the command itself divides":  {observation{status{Exit: 22, Error: "Error EINVAL: ZeroDivisionError: float division by zero"}, stopped}, false, true},
		"another error of the module": {observation{refuses, []string{"Module 'pg_autoscaler' has failed: x"}}, false, true},
	} {
		symptoms, err := judge(c.o)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
