package harness

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

// RGWBackendAdmin runs an administrative command in the gateway's zone.
func RGWBackendAdmin(t *testing.T, ctx context.Context, gateway *rgw.Gateway, args ...string) []byte {
	t.Helper()
	result, err := gateway.Admin(ctx, args...)
	if err != nil {
		// Only command/subcommand are safe: later arguments can be role
		// policies or secret keys. Native output remains redacted by Admin.
		t.Fatalf("RGW backend native %s: %v", strings.Join(args[:min(2, len(args))], " "), err)
	}
	return result
}

// RGWResultBody is the classified body of an S3 response whose status may
// be sent before the operation finishes: CompleteMultipartUpload and
// CopyObject can answer 200 and then report an S3 Error document in the
// body. Error is true for such a document, whatever its namespace, and Code
// and Message are its fields; otherwise the root is the expected result.
type RGWResultBody struct {
	Error   bool
	Code    string
	Message string
}

// RGWClassifyResultBody classifies body by its XML root element: an Error
// root, in any namespace, is an S3 error; the root named root, in any
// namespace, is the operation's result. Any other root, or a body without
// one, is an error. The entire document must be well-formed, with no second
// root or non-whitespace text outside it. Operation-specific fields remain
// the caller's responsibility.
func RGWClassifyResultBody(body []byte, root string) (RGWResultBody, error) {
	decoder := xml.NewDecoder(bytes.NewReader(body))
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return RGWResultBody{}, errors.New("body has no XML root element")
		}
		if err != nil {
			return RGWResultBody{}, fmt.Errorf("body is not XML: %w", err)
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			if text, ok := token.(xml.CharData); ok && len(bytes.TrimSpace(text)) != 0 {
				return RGWResultBody{}, errors.New("text before XML root")
			}
			continue
		}
		var result RGWResultBody
		switch start.Name.Local {
		case "Error":
			var failure struct {
				Code    string `xml:"Code"`
				Message string `xml:"Message"`
			}
			if err := decoder.DecodeElement(&failure, &start); err != nil {
				return RGWResultBody{}, fmt.Errorf("S3 Error document: %w", err)
			}
			result = RGWResultBody{Error: true, Code: failure.Code, Message: failure.Message}
		case root:
			if err := decoder.Skip(); err != nil {
				return RGWResultBody{}, fmt.Errorf("incomplete result document: %w", err)
			}
		default:
			return RGWResultBody{}, fmt.Errorf("XML root %q is neither %s nor Error", start.Name.Local, root)
		}
		for {
			tail, err := decoder.Token()
			if errors.Is(err, io.EOF) {
				return result, nil
			}
			if err != nil {
				return RGWResultBody{}, fmt.Errorf("invalid XML suffix: %w", err)
			}
			switch value := tail.(type) {
			case xml.CharData:
				if len(bytes.TrimSpace(value)) == 0 {
					continue
				}
			case xml.Comment, xml.ProcInst:
				continue
			}
			return RGWResultBody{}, errors.New("content after XML root")
		}
	}
}
