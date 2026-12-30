package over_1024_persistent_topics_stall_notifications_test

import "errors"

// delivery reports which events arrived: that of the persistent topic and that of
// the other one.
type delivery struct{ Persistent, Direct bool }

// judge returns the symptom that the event of the persistent topic did not
// arrive. The other event is the control and must have arrived.
func judge(got delivery) ([]string, error) {
	switch {
	case !got.Direct:
		return nil, errors.New("control not established: the event of the topic that is not persistent did not arrive")
	case !got.Persistent:
		return []string{"the event of a persistent topic is not delivered"}, nil
	}
	return nil, nil
}
