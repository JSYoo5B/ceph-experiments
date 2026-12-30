package autoscaler_unmanaged_pool_uses_budget_test

import (
	"slices"
	"testing"
)

func TestParseStatus(t *testing.T) {
	got, err := parseStatus(0, `[{"pool_name":"tc-unmanaged","pg_num_target":63},{"pool_name":".mgr","pg_num_target":1}]`)
	if err != nil || got.Exit != 0 || len(got.Targets) != 2 || got.Targets[unmanaged] != 63 {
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
	works := status{Targets: map[string]int{unmanaged: wholeBudget}}
	fails := status{Exit: 22, Error: "Error EINVAL: ZeroDivisionError: float division by zero"}
	stopped := []string{"Module 'pg_autoscaler' has failed: float division by zero"}
	for name, c := range map[string]struct {
		o                     observation
		reproduced, wantError bool
	}{
		"both fail":                   {observation{fails, stopped}, true, false},
		"both work":                   {observation{works, nil}, false, false},
		"only the command fails":      {observation{fails, nil}, false, true},
		"only the module fails":       {observation{works, stopped}, false, true},
		"another error":               {observation{status{Exit: 22, Error: "KeyError"}, stopped}, false, true},
		"another error of the module": {observation{fails, []string{"Module 'pg_autoscaler' has failed: x"}}, false, true},
		"the old PG count":            {observation{status{Targets: map[string]int{unmanaged: 31}}, nil}, false, true},
	} {
		symptoms, err := judge(c.o)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
