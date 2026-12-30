package client_evict_without_filter_evicts_all_test

import (
	"fmt"
	"slices"
	"strings"
)

// client is what a client showed after a command.
type client struct {
	// Session reports whether the MDS has a session of the client.
	Session bool `json:"session"`
	// Blocked reports whether its address is on the blocklist of the OSDs.
	Blocked bool `json:"blocked"`
	// Writes reports whether it could make a file with data.
	Writes bool `json:"writes"`
}

var (
	serving = client{Session: true, Writes: true}
	evicted = client{Blocked: true}
)

// eviction is the result of one eviction command and the clients after it.
type eviction struct {
	Exit    int      `json:"exit"`
	Output  string   `json:"output"`
	Clients []client `json:"clients"`
}

// refused reports whether the command was refused because it has no filter: 22 is the
// exit code of ceph for EINVAL.
func (e eviction) refused() bool {
	return e.Exit == 22 && strings.Contains(e.Output, "saw 0 of filters")
}

type report struct {
	Start    []client `json:"start"`
	ByID     eviction `json:"by_id"`
	NoFilter eviction `json:"no_filter"`
}

// judge returns the symptom that the command without a filter evicted the two
// clients that were left. Without it the command must be refused for the missing
// filter, and both must still be served. As controls, all clients are served at
// first, and the eviction by ID affects only the third one.
func judge(r report) ([]string, error) {
	left := []client{serving, serving, evicted}
	switch {
	case !slices.Equal(r.Start, []client{serving, serving, serving}):
		return nil, fmt.Errorf("control not established: the clients before the commands: %+v", r.Start)
	case r.ByID.Exit != 0 || !slices.Equal(r.ByID.Clients, left):
		return nil, fmt.Errorf("control not established: the eviction by ID: %+v", r.ByID)
	case r.NoFilter.Exit == 0 && slices.Equal(r.NoFilter.Clients, []client{evicted, evicted, evicted}):
		return []string{"the command without a filter evicted and blocklisted every client"}, nil
	case !r.NoFilter.refused() || !slices.Equal(r.NoFilter.Clients, left):
		return nil, fmt.Errorf("the command without a filter neither evicted every client nor was refused: %+v", r.NoFilter)
	}
	return nil, nil
}
