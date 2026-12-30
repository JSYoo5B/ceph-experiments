package user_quota_checked_against_writer_stats_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		replies               []reply
		objects               int
		reproduced, wantError bool
	}{
		"all were stored":         {[]reply{stored, stored}, quota + 2, true, false},
		"all were refused":        {[]reply{refused, refused}, quota, false, false},
		"only the first":          {[]reply{stored, refused}, quota + 1, false, true},
		"stored, but not there":   {[]reply{stored, stored}, quota, false, true},
		"refused, but there":      {[]reply{refused, refused}, quota + 1, false, true},
		"refused for the policy":  {[]reply{{Status: 403, Code: "AccessDenied"}}, quota, false, true},
		"no upload":               {nil, quota, false, true},
		"objects of the owner go": {[]reply{refused, refused}, quota - 1, false, true},
	} {
		symptoms, err := judge(c.replies, c.objects)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
