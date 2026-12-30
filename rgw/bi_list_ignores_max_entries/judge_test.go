package bi_list_ignores_max_entries_test

import "fmt"

// The bucket has more objects than the limit of the command.
const objects, limit = 100, 10

// judge returns the symptom that the command prints all entries.
func judge(entries int) ([]string, error) {
	switch entries {
	case objects:
		return []string{"bi list prints all entries in spite of its limit"}, nil
	case limit:
		return nil, nil
	}
	return nil, fmt.Errorf("%d entries with a limit of %d", entries, limit)
}
