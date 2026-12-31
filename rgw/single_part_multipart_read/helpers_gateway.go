package single_part_multipart_read

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// process is the start time of the gateway process in clock ticks, which tells it from a
// later one.
type process uint64

// readProcess reads process 1 of the container of the gateway, which is radosgw.
func readProcess(lab *harness.Lab) process {
	lab.T.Helper()
	p, err := parseProcessStat(lab.ExecIn(lab.Gateway, "cat", "/proc/1/stat"))
	if err != nil {
		lab.T.Fatalf("the gateway process cannot be read: %v", err)
	}
	return p
}

// requireSameProcess requires that the gateway process still runs.
func requireSameProcess(lab *harness.Lab, want process) {
	lab.T.Helper()
	if got := readProcess(lab); got != want {
		lab.T.Fatalf("condition not established: another gateway process runs: it started at %d, and the first one at %d", got, want)
	}
}

// parseProcessStat reads the start time from the text of /proc/<pid>/stat. The command name
// is in parentheses and can have spaces and parentheses, so the fields are counted from the
// last closing one.
func parseProcessStat(text string) (process, error) {
	end := strings.LastIndexByte(text, ')')
	if end < 0 {
		return 0, fmt.Errorf("no command name in %q", text)
	}
	// The first of the fields is field 3, and the start time is field 22.
	fields := strings.Fields(text[end+1:])
	if len(fields) < 20 {
		return 0, fmt.Errorf("only %d fields after the command name in %q", len(fields), text)
	}
	start, err := strconv.ParseUint(fields[19], 10, 64)
	return process(start), err
}
