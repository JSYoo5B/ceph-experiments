package abort_during_complete_removes_tail_data_test

import "fmt"

// observation has the statuses of the completion, the abort and the download, and whether the
// download had the data.
type observation struct {
	Complete, Abort, Download int
	Right                     bool
}

// judge returns the symptom that the data of the object is gone.
func judge(o observation) ([]string, error) {
	switch {
	case o.Complete == 200 && o.Abort == 204 && o.Download == 404:
		return []string{"the abort has deleted the data of the completed object"}, nil
	case o.Complete == 200 && o.Abort >= 400 && o.Download == 200 && o.Right:
		return nil, nil
	}
	return nil, fmt.Errorf("an abort during the completion: %+v", o)
}
