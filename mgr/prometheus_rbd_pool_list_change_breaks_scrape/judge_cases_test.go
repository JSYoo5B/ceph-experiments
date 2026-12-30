package prometheus_rbd_pool_list_change_breaks_scrape_test

import (
	"slices"
	"testing"
)

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		failures              failures
		reproduced, wantError bool
	}{
		"no failure":       {failures{}, false, false},
		"one lost":         {failures{1, 1}, true, false},
		"another error":    {failures{1, 0}, false, true},
		"it does not end":  {failures{3, 3}, false, true},
		"error of another": {failures{0, 1}, false, true},
	} {
		symptoms, err := judge(c.failures)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}

func TestExportedPools(t *testing.T) {
	const metrics = "# TYPE ceph_rbd_write_ops counter\n" +
		"ceph_rbd_write_ops{pool=\"b\",namespace=\"\",image=\"image\"} 1.0\n" +
		"ceph_rbd_write_ops{pool=\"a\",namespace=\"\",image=\"image\"} 0.0\n" +
		"ceph_rbd_read_ops{pool=\"c\",namespace=\"\",image=\"image\"} 1.0\n"
	if got := exportedPools(metrics); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("got %q", got)
	}
}

func TestCountFailures(t *testing.T) {
	log := "[prometheus ERROR root] failed to collect metrics:\nTraceback (most recent call last):\n" + sizeChanged + "\n"
	if got := countFailures(log); got != (failures{1, 1}) {
		t.Errorf("got %+v", got)
	}
}
