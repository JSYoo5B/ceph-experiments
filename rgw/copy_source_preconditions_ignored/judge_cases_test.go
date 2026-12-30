package copy_source_preconditions_ignored_test

import "testing"

func TestJudge(t *testing.T) {
	made := attempt{Status: 200, Data: sourceData}
	refused := attempt{Status: 412, Code: "PreconditionFailed", Data: oldData}
	notModified := attempt{Condition: ifNoneMatch, Status: 304, Data: oldData}
	for name, c := range map[string]struct {
		match, noneMatch      attempt
		reproduced, wantError bool
	}{
		"both copied":                  {made, made, true, false},
		"both refused":                 {refused, refused, false, false},
		"refused with 304":             {refused, notModified, false, false},
		"304 for If-Match":             {attempt{Condition: ifMatch, Status: 304, Data: oldData}, notModified, false, true},
		"304, but replaced":            {refused, attempt{Condition: ifNoneMatch, Status: 304, Data: sourceData}, false, true},
		"only If-Match is ignored":     {made, refused, false, true},
		"only If-None-Match ignored":   {refused, made, false, true},
		"refused, but replaced":        {attempt{Status: 412, Code: "PreconditionFailed", Data: sourceData}, refused, false, true},
		"copied, but not replaced":     {made, attempt{Status: 200, Data: oldData}, false, true},
		"an error in the 200 response": {attempt{Status: 200, Code: "InternalError", Data: sourceData}, made, false, true},
		"refused for another reason":   {refused, attempt{Status: 400, Code: "InvalidRequest", Data: oldData}, false, true},
	} {
		symptoms, err := judge(c.match, c.noneMatch)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
