package multisite_attr_change_on_secondary_not_synced_test

import "fmt"

// attributes are the value of the tag of an object and whether everyone may read it.
type attributes struct {
	Tag    string
	Public bool
}

var initial, changed = attributes{"old", true}, attributes{"new", false}

// observation has the attributes of the replicated object in both zones after the
// change in the second one.
type observation struct {
	First, Second attributes
}

// judge returns the symptom that the first zone has the attributes from before the
// change.
func judge(o observation) ([]string, error) {
	switch {
	case o.Second != changed:
		return nil, fmt.Errorf("condition not established: the second zone has %+v", o.Second)
	case o.First == initial:
		return []string{"a change of tags and access rights in the second zone does not reach the first"}, nil
	case o.First != changed:
		return nil, fmt.Errorf("the first zone has %+v", o.First)
	}
	return nil, nil
}
