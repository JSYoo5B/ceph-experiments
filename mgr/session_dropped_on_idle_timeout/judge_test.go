package session_dropped_on_idle_timeout_test

import (
	"fmt"
	"strings"
)

// activity is what the log of an OSD shows about its session with the manager.
type activity struct {
	// Reports is the number of reports that the OSD sent.
	Reports int
	// Idle is the number of connections to the manager that the OSD closed as idle.
	Idle int
	// Sessions is the number of sessions that it started.
	Sessions int
}

// readActivity counts the lines of the log of an OSD. manager is the address of the active
// manager in the lines about connections.
func readActivity(log, manager string) activity {
	var a activity
	for line := range strings.Lines(log) {
		switch {
		case strings.Contains(line, "mgrc") && strings.Contains(line, "encoded ") && strings.Contains(line, " bytes"):
			a.Reports++
		case strings.Contains(line, "mgrc") && strings.Contains(line, "Starting new session with"):
			a.Sessions++
		case strings.Contains(line, "tick idle (") && strings.Contains(line, ">> ") && strings.Contains(line, manager):
			a.Idle++
		}
	}
	return a
}

func (a activity) minus(b activity) activity {
	return activity{a.Reports - b.Reports, a.Idle - b.Idle, a.Sessions - b.Sessions}
}

// minReports is the least number of reports in five minutes. Even the default period of five
// seconds gives 60.
const minReports = 50

// judge returns the symptom that the OSD with the short timeout closed its session as idle
// again and again while it sent reports. Without it the session must have stayed open. The
// OSD with the default timeout is the control.
func judge(short, control activity) ([]string, error) {
	if control.Reports < minReports || control.Idle != 0 || control.Sessions != 0 {
		return nil, fmt.Errorf("control not established: the OSD with the default timeout: %+v", control)
	}
	if short.Reports < minReports {
		return nil, fmt.Errorf("condition not established: the OSD with the short timeout sent few reports: %+v", short)
	}
	switch {
	case short.Idle == 0 && short.Sessions == 0:
		return nil, nil
	case short.Idle >= 2 && short.Sessions == short.Idle:
		return []string{"the OSD closes its session with the manager as idle although it sends reports"}, nil
	}
	return nil, fmt.Errorf("the sessions ended in another way: %+v", short)
}
