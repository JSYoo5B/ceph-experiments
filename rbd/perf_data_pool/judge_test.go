package perf_data_pool_test

import "fmt"

type row struct {
	Pool      string
	Image     string
	Namespace *string `json:"pool_namespace"`
	Writes    float64 `json:"write_ops"`
}

type sample struct{ Global, Control, Data []row }
type observation struct {
	Samples []sample
	CLI     []row
}

func active(rows []row, pool, name string) bool {
	for _, r := range rows {
		if r.Pool == pool && r.Image == name && r.Namespace != nil && *r.Namespace == "" && r.Writes > 0 {
			return true
		}
	}
	return false
}

func judge(o observation) ([]string, error) {
	if len(o.Samples) != 3 {
		return nil, fmt.Errorf("need three consecutive samples")
	}
	const meta = "rbd-meta"
	for i, s := range o.Samples {
		if !active(s.Global, meta, "striped") || !active(s.Global, "rbd-control", "replicated") || len(s.Control) != 1 || !active(s.Control, "rbd-control", "replicated") {
			return nil, fmt.Errorf("sample %d: missing or inconsistent write controls", i)
		}
		if s.Data == nil || len(s.Data) != len(o.Samples[0].Data) || len(s.Data) > 1 || len(s.Data) == 1 && !active(s.Data, meta, "striped") {
			return nil, fmt.Errorf("sample %d: invalid or inconsistent EC reply", i)
		}
	}
	if len(o.Samples[0].Data) == 0 {
		if o.CLI != nil {
			return nil, fmt.Errorf("unexpected CLI observation with empty stats")
		}
		return []string{"active image absent under its data-pool filter"}, nil
	}
	if len(o.CLI) != 1 || !active(o.CLI, meta, "striped") {
		return nil, fmt.Errorf("filtered CLI did not confirm active metadata identity")
	}
	return nil, nil
}
