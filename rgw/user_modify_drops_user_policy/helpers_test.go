package user_modify_drops_user_policy

import (
	"net/http"
	"testing"
)

func TestPolicyList(t *testing.T) {
	ok := answer{Status: http.StatusOK}
	for name, c := range map[string]struct {
		list       policyList
		none, only bool
	}{
		"no such entity":  {policyList{Answer: answer{http.StatusNotFound, "NoSuchEntity"}}, true, false},
		"an empty list":   {policyList{Answer: ok}, true, false},
		"the policy":      {policyList{Answer: ok, Names: []string{"policy"}}, false, true},
		"another policy":  {policyList{Answer: ok, Names: []string{"other"}}, false, false},
		"one more policy": {policyList{Answer: ok, Names: []string{"policy", "other"}}, false, false},
		"the list failed": {policyList{Answer: answer{http.StatusInternalServerError, "InternalError"}}, false, false},
		"another missing": {policyList{Answer: answer{http.StatusNotFound, "NoSuchKey"}}, false, false},
	} {
		if got := c.list; got.none() != c.none || got.only("policy") != c.only {
			t.Errorf("%s: none %t, only %t", name, got.none(), got.only("policy"))
		}
	}
}
