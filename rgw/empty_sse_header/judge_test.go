package empty_sse_header_test

import (
	"encoding/xml"
	"fmt"
	"net/http"
)

type sseFailure struct {
	XMLName xml.Name `xml:"Error"`
	Code    string   `xml:"Code"`
	Message string   `xml:"Message"`
}

// sseResult is the native answer to one PUT.
type sseResult struct {
	Code       int
	Failure    sseFailure
	Encryption string
	VersionID  string
}

// emptyPUT is a PUT with the empty header and the state that was read after it.
type emptyPUT struct {
	Name   string
	Answer sseResult
	// Unchanged means that the state is the one from before the PUT, Stored
	// that the PUT's bytes are stored without encryption.
	Unchanged, Stored bool
}

// judge returns a symptom for each PUT that was accepted and stored without
// encryption. Every other PUT must have been refused as invalid, and the state
// that was read must confirm either answer.
func judge(puts ...emptyPUT) ([]string, error) {
	var symptoms []string
	for _, p := range puts {
		r := p.Answer
		switch {
		case r.Code == http.StatusOK && r.Encryption == "" && p.Stored:
			symptoms = append(symptoms, p.Name+": empty algorithm accepted and stored without SSE")
		case r.Code == http.StatusBadRequest && r.Failure.Code == "InvalidArgument" && p.Unchanged:
		default:
			return nil, fmt.Errorf("%s: unqualified outcome status=%d code=%s message=%q response-sse=%q unchanged=%t stored-ordinary=%t",
				p.Name, r.Code, r.Failure.Code, r.Failure.Message, r.Encryption, p.Unchanged, p.Stored)
		}
	}
	return symptoms, nil
}
