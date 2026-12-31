package autoscaler_unmanaged_pool_uses_budget

import (
	"slices"
	"testing"
)

func TestParseStatus(t *testing.T) {
	got, err := parseStatus(0, `[{"pool_name":"tc-unmanaged","pg_num_target":63},{"pool_name":".mgr","pg_num_target":1}]`)
	if err != nil || got.Exit != 0 || len(got.Targets) != 2 || got.Targets["tc-unmanaged"] != 63 {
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
