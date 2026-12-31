package prometheus_rbd_pool_list_change_breaks_scrape

import (
	"slices"
	"testing"
)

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
