package rgw_legacy_replication_destination_test

import "testing"

func TestJudgeDestinations(t *testing.T) {
	for _, tc := range []struct {
		name, fresh, legacy string
		reproduced, refuse  bool
	}{
		{"single prefix", arn, arn, false, false},
		{"double prefix", arn, prefix + arn, true, false},
		{"fresh also doubled", prefix + arn, prefix + arn, false, true},
		{"fresh missing", "", arn, false, true},
		{"legacy missing", arn, "", false, true},
		{"bare bucket", arn, destination, false, true},
		{"different bucket", arn, prefix + "other", false, true},
		{"triple prefix", arn, prefix + prefix + arn, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			symptoms, err := judgeDestinations(tc.fresh, tc.legacy)
			if (err != nil) != tc.refuse || (len(symptoms) > 0) != tc.reproduced {
				t.Fatalf("symptoms %v, error %v, want reproduced=%t refuse=%t", symptoms, err, tc.reproduced, tc.refuse)
			}
		})
	}
}
