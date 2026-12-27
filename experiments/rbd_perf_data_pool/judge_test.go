package rbd_perf_data_pool_test

import "testing"

func TestJudge(t *testing.T) {
	ns := ""
	ec := row{"rbd-meta", "striped", &ns, 1}
	control := row{"rbd-control", "replicated", &ns, 2}
	wrong := row{"rbd-data", "striped", &ns, 1}
	idle := row{"rbd-meta", "striped", &ns, 0}
	for _, tc := range []struct {
		name           string
		data, cli      []row
		change         func(*sample)
		repro, invalid bool
	}{
		{"empty", []row{}, nil, nil, true, false},
		{"metadata", []row{ec}, []row{ec}, nil, false, false},
		{"missing", nil, nil, nil, false, true},
		{"idle", []row{idle}, nil, nil, false, true},
		{"wrong pool", []row{wrong}, []row{ec}, nil, false, true},
		{"wrong CLI", []row{ec}, []row{wrong}, nil, false, true},
		{"missing CLI", []row{ec}, nil, nil, false, true},
		{"unstable", []row{}, nil, func(s *sample) { s.Data = []row{ec} }, false, true},
		{"no control", []row{}, nil, func(s *sample) { s.Control = nil }, false, true},
		{"no global EC", []row{}, nil, func(s *sample) { s.Global = []row{control} }, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := sample{[]row{ec, control}, []row{control}, tc.data}
			o := observation{[]sample{s, s, s}, tc.cli}
			if tc.change != nil {
				tc.change(&o.Samples[1])
			}
			symptoms, err := judge(o)
			if (err != nil) != tc.invalid || (len(symptoms) > 0) != tc.repro {
				t.Fatalf("%v, %v", symptoms, err)
			}
		})
	}
}
