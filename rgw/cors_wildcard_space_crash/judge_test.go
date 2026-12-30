package cors_wildcard_space_crash_test

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
)

// reply is the answer to a request, or Lost if the connection ended without
// one.
type reply struct {
	Status int
	// AllowOrigin is the origin that a preflight allows.
	AllowOrigin string
	Lost        bool
}

// gateway is what the gateway showed after the preflight.
type gateway struct {
	Running bool
	// Crash is the report of the signal that ended the gateway, if its log has
	// one.
	Crash string
}

// storedOrigin returns the only origin in a CORS document.
func storedOrigin(document []byte) string {
	var cors struct {
		Rules []struct {
			Origins []string `xml:"AllowedOrigin"`
		} `xml:"CORSRule"`
	}
	if xml.Unmarshal(document, &cors) != nil || len(cors.Rules) != 1 || len(cors.Rules[0].Origins) != 1 {
		return ""
	}
	return cors.Rules[0].Origins[0]
}

// crashReport returns the report of the signal handler of the daemon with its
// backtrace. It is empty without one.
func crashReport(log string) string {
	_, report, found := strings.Cut(log, "*** Caught signal ")
	if !found {
		return ""
	}
	report, _, _ = strings.Cut(report, " NOTE: ")
	return "*** Caught signal " + report
}

// judge returns the symptom that the preflight ended the gateway with a signal.
// Reading the first element of an empty list is undefined, so the signal can be
// a segmentation fault or an abort. Without the symptom the preflight must have
// an answer, whether it allows the origin or not, and the GET after it must
// succeed.
func judge(preflight reply, g gateway, get reply) ([]string, error) {
	crashed := strings.HasPrefix(g.Crash, "*** Caught signal (Segmentation fault) **") ||
		strings.HasPrefix(g.Crash, "*** Caught signal (Aborted) **")
	switch {
	case preflight.Lost && !g.Running && get.Lost && crashed:
		return []string{"the gateway crashed and the preflight request got no answer"}, nil
	case preflight.Lost || !g.Running || g.Crash != "" || get.Status != http.StatusOK:
		return nil, fmt.Errorf("the gateway failed in another way: %+v, %+v, GET %+v", preflight, g, get)
	case preflight.Status != http.StatusOK && preflight.Status != http.StatusForbidden:
		return nil, fmt.Errorf("the preflight was neither allowed nor refused: %+v", preflight)
	}
	return nil, nil
}
