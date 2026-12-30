package dashboard_evict_one_client_evicts_all_test

import "fmt"

// client is one of the two clients.
type client struct {
	ID     int  `json:"id"`
	Writes bool `json:"writes"`
}

// fate reports whether a client still has its session and can write.
type fate struct{ Session, Writes bool }

var whole = fate{Session: true, Writes: true}

// outcome is what became of the client that was evicted and of the other one.
type outcome struct{ Chosen, Other fate }

// judge returns the symptom that both clients were evicted. The chosen one must
// be.
func judge(o outcome) ([]string, error) {
	switch o {
	case outcome{Other: whole}:
		return nil, nil
	case outcome{}:
		return []string{"the eviction of one client evicts the other one too"}, nil
	}
	return nil, fmt.Errorf("neither one nor both clients were evicted: %+v", o)
}
