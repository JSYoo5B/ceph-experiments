package omap_datalog_info_without_shard

import "testing"

func TestParseStatus(t *testing.T) {
	for name, c := range map[string]struct {
		code int
		out  string
		want status
	}{
		"empty": {
			out:  "2026-12-31T10:48:54.963+0000 77fb0776d640  0 a line [1]\n[\n  {\"marker\": \"\"},\n  {\"marker\": \"\"}\n]\n",
			want: status{Shards: 2, Empty: true},
		},
		"with an entry": {
			out:  `[{"marker": ""}, {"marker": "1_1735641600.000000_1.1"}]`,
			want: status{Shards: 2},
		},
		"incomplete reply": {
			code: 5, out: "failed to get info from data_log.1: End of buffer [buffer:2]",
			want: status{ExitCode: 5, EndOfBuffer: true},
		},
		"other error": {
			code: 2, out: "ERROR: No such file or directory",
			want: status{ExitCode: 2},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := parseStatus(t, c.code, c.out); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
