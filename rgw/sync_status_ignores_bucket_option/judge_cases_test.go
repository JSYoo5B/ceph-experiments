package sync_status_ignores_bucket_option_test

import "testing"

func TestJudge(t *testing.T) {
	const (
		zone    = "metadata sync syncing\n  data sync source: 1 (first)\n"
		refusal = "ERROR: 'sync status' command does not support --bucket option.\nUse 'radosgw-admin bucket sync status --bucket=<bucketname>' instead.\n"
	)
	for name, c := range map[string]struct {
		answer
		symptom, failure bool
	}{
		"the state of the zone":  {answer{0, zone}, true, false},
		"the option is refused":  {answer{22, refusal}, false, false},
		"another error":          {answer{5, "ERROR: could not init bucket"}, false, true},
		"a warning and a status": {answer{0, "Use bucket sync status"}, false, true},
	} {
		symptoms, err := judge(c.answer)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
