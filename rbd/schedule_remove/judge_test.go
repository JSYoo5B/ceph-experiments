package schedule_remove_test

import "fmt"

// Both handlers use the same parser. Require all four empty-policy
// calls to agree so a partial change cannot pass a boundary check.
func judge(results map[string][]int) ([]string, error) {
	var symptoms []string
	for _, handler := range []string{"trash purge", "mirror snapshot"} {
		codes := results[handler]
		if len(codes) != 4 || codes[2] != 22 || codes[3] != 22 {
			return nil, fmt.Errorf("%s: incomplete results or populated policy did not return EINVAL: %v", handler, codes)
		}
		for i, arg := range []string{"interval", "start time"} {
			switch codes[i] {
			case 0:
				symptoms = append(symptoms, handler+" accepted invalid "+arg+" without a policy")
			case 22:
			default:
				return nil, fmt.Errorf("%s: unexpected empty-policy %s exit %d", handler, arg, codes[i])
			}
		}
	}
	if len(symptoms) != 0 && len(symptoms) != 4 {
		return nil, fmt.Errorf("inconsistent empty-policy results: %v", results)
	}
	return symptoms, nil
}
