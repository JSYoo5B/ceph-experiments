package autoscaler_zero_target_per_root

import (
	"slices"
	"testing"
)

func TestParseStatus(t *testing.T) {
	got, err := parseStatus(0, `[{"pool_name":"tc-class"},{"pool_name":".mgr"}]`)
	if err != nil || got.Exit != 0 || !slices.Equal(got.Pools, []string{"tc-class", ".mgr"}) {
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

func TestCommandRefusedAfterDivisionByZero(t *testing.T) {
	const answer = "Error EIO: Module 'pg_autoscaler' has experienced an error and cannot handle commands: "
	for name, c := range map[string]struct {
		s    status
		want bool
	}{
		"the module has stopped":     {status{Exit: 5, Error: answer + "float division by zero"}, true},
		"another error stopped it":   {status{Exit: 5, Error: answer + "KeyError"}, false},
		"the command itself divides": {status{Exit: 22, Error: "Error EINVAL: ZeroDivisionError: float division by zero"}, false},
		"the command succeeds":       {status{Pools: []string{"tc-class"}}, false},
	} {
		if got := c.s.commandRefusedAfterDivisionByZero(); got != c.want {
			t.Errorf("%s: got %t", name, got)
		}
	}
}
