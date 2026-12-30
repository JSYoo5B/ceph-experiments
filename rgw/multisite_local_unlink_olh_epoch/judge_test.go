package multisite_local_unlink_olh_epoch_test

import "fmt"

// observation has the versions that both zones return for the object with the deletes.
type observation struct {
	Secondary, Master string
}

// judge returns the symptom that the secondary zone hides the newest version.
func judge(o observation) ([]string, error) {
	switch o {
	case observation{Secondary: "3", Master: "4"}:
		return []string{"the secondary zone returns an older version than the master zone"}, nil
	case observation{Secondary: "4", Master: "4"}:
		return nil, nil
	}
	return nil, fmt.Errorf("the zones return %+v", o)
}
