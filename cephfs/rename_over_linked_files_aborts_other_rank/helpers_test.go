package rename_over_linked_files_aborts_other_rank

import "testing"

func TestFailedAssertion(t *testing.T) {
	const log = "started\n/src/mds/MDCache.cc: In function 'void MDCache::handle_dentry_link(const ceph::cref_t<MDentryLink>&)' thread 7f time 1\n/src/mds/MDCache.cc: 11400: FAILED ceph_assert(dnl->is_null())\n ceph version\n"
	if got := failedAssertion(log); got != linkAssertion {
		t.Errorf("got %q, want %q", got, linkAssertion)
	}
	if got := failedAssertion("started\n"); got != "" {
		t.Errorf("got %q without an assertion", got)
	}
}
