package bad_trailer_signature_abort_test

import (
	"fmt"
	"net/http"
	"strings"
)

// reply is the answer to a request, or Lost if the connection ended without
// one.
type reply struct {
	Status int
	// Code is the S3 error code of a refused request, and Body the body of a
	// successful one.
	Code, Body string
	Lost       bool
}

// gateway is what the gateway showed after the upload.
type gateway struct {
	Running bool
	// Crash is the report of the signal that ended the gateway, if its log has
	// one.
	Crash string
	// Cause is the exception that nobody caught before this signal.
	Cause string
}

// signatureError is the exception of the check of the trailer. rgw::io::Exception
// is another name of std::system_error, and ERR_SIGNATURE_NO_MATCH is 2027.
const signatureError = "std::system_error: Unknown error 2027"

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

// abortCause returns the type and the message of the exception that ended the
// daemon. It is empty without one before the report of the signal.
func abortCause(log string) string {
	log, _, crashed := strings.Cut(log, "*** Caught signal ")
	_, after, thrown := strings.Cut(log, "terminate called after throwing an instance of '")
	if !crashed || !thrown {
		return ""
	}
	name, after, _ := strings.Cut(after, "'")
	_, message, _ := strings.Cut(after, "what():")
	message, _, _ = strings.Cut(message, "\n")
	return name + ": " + strings.TrimSpace(message)
}

// judge returns the symptom that the upload aborted the gateway because nobody
// caught the exception of the wrong signature. Without it the
// upload must be refused for its signature, and the GET after it must succeed.
func judge(upload reply, g gateway, get reply) ([]string, error) {
	switch {
	case upload.Lost && !g.Running && get.Lost && strings.HasPrefix(g.Crash, "*** Caught signal (Aborted) **") && g.Cause == signatureError:
		return []string{"the gateway aborted on the wrong signature and the upload got no answer"}, nil
	case upload.Lost || !g.Running || g.Crash != "" || get.Status != http.StatusOK || get.Body != payload:
		return nil, fmt.Errorf("the gateway failed in another way: %+v, %+v, GET %+v", upload, g, get)
	case upload.Status != http.StatusForbidden || upload.Code != "SignatureDoesNotMatch":
		return nil, fmt.Errorf("the upload was not refused for its signature: %+v", upload)
	}
	return nil, nil
}
