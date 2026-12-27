package rgw_kms_failure_modes_test

import "testing"

func TestTransitRetryAuditDetectsADispatchedDeleteWithoutAReply(t *testing.T) {
	const path = "tctransit/keys/orphan"
	audit := []byte(`{"type":"response","request":{"path":"tctransit/keys/orphan/config","operation":"update"}}`)
	before := rgwSSES3KeyAudit(t, audit, path)
	if before.configured != 1 || before.attempts != 0 {
		t.Fatal("unexpected initial key audit")
	}
	audit = append(audit, []byte("\n"+`{"type":"request","request":{"path":"tctransit/keys/orphan","operation":"delete"}}`)...)
	after := rgwSSES3KeyAudit(t, audit, path)
	if after == before || after.attempts != 1 || after.deleted != 0 {
		t.Fatal("missed the new in-flight deletion")
	}
}

func TestTransitKeyAbsenceRequiresNotFound(t *testing.T) {
	for _, tc := range []struct {
		status          int
		retained, valid bool
	}{
		{200, true, true}, {404, false, true},
		{403, false, false}, {500, false, false}, {204, false, false},
	} {
		retained, err := transitKeyRetained(tc.status)
		if retained != tc.retained || (err == nil) != tc.valid {
			t.Errorf("HTTP %d: retained=%t error=%v", tc.status, retained, err)
		}
	}
}

func TestTransitDeletionEvidence(t *testing.T) {
	for _, tc := range []struct {
		audit                 rgwSSES3KeyOutcome
		stops, allowed, valid bool
	}{
		{rgwSSES3KeyOutcome{configured: 1}, true, true, true},
		{rgwSSES3KeyOutcome{configured: 1}, true, false, true},
		{rgwSSES3KeyOutcome{configured: 1, attempts: 1, deleted: 1}, false, true, true},
		{rgwSSES3KeyOutcome{configured: 1, attempts: 1, refused: 1}, false, false, true},
		{rgwSSES3KeyOutcome{}, true, true, false},
		{rgwSSES3KeyOutcome{configured: 1, attempts: 1}, true, true, false},
		{rgwSSES3KeyOutcome{configured: 1, attempts: 1, deleted: 1}, true, true, false},
		{rgwSSES3KeyOutcome{configured: 1, attempts: 1, refused: 1}, false, true, false},
		{rgwSSES3KeyOutcome{configured: 1}, false, false, false},
		{rgwSSES3KeyOutcome{configured: 1, attempts: 1, deleted: 1}, false, false, false},
	} {
		if tc.audit.valid(tc.stops, tc.allowed) != tc.valid {
			t.Errorf("unexpected verdict for %+v", tc)
		}
	}
}
