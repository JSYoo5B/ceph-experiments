package dns_srv_reply_over_512_bytes_test

import (
	"fmt"
	"slices"
	"strings"
)

// limit is the size of the buffer of an affected client in bytes.
const limit = 512

// lookup is a DNS reply. First is the offset at which its first record ends.
type lookup struct {
	Size    int `json:"size"`
	Records int `json:"records"`
	First   int `json:"first"`
}

// result is what "ceph status" gave. Output has its messages too.
type result struct {
	ExitCode  int
	Output    string
	HasStatus bool
}

func (r result) connected() bool { return r.ExitCode == 0 && r.HasStatus }

// missing are the messages of a client without the address of a monitor. Which of them it
// prints depends on what is in the memory behind its buffer.
var missing = []string{"unable to get monitor info from DNS SRV", "cannot identify monitors to contact"}

// unanswered is the message of a client whose DNS query failed. It ends with the messages
// above too. A reply that is too long for the buffer does not count as a failure.
const unanswered = "failed for service"

// judge returns the symptom that the client ended because it found no monitor in
// the DNS. Without it the client must print the status.
func judge(r result) ([]string, error) {
	found := slices.ContainsFunc(missing, func(message string) bool { return strings.Contains(r.Output, message) })
	switch {
	case strings.Contains(r.Output, unanswered):
		return nil, fmt.Errorf("the DNS query of the client failed: %+v", r)
	case r.ExitCode != 0 && !r.HasStatus && found:
		return []string{"the client finds no monitor in a DNS reply of more than 512 bytes"}, nil
	case !r.connected():
		return nil, fmt.Errorf("the client failed for another reason: %+v", r)
	}
	return nil, nil
}
