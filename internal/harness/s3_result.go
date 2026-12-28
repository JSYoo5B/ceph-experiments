package harness

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
)

// S3ResultBody is the classified body of an S3 response whose status may
// be sent before the operation finishes: CompleteMultipartUpload and
// CopyObject can answer 200 and then report an S3 Error document in the
// body. Error is true for such a document, whatever its namespace, and Code
// and Message are its fields; otherwise the root is the expected result.
type S3ResultBody struct {
	Error   bool
	Code    string
	Message string
}

// S3ClassifyResultBody classifies body by its XML root element: an Error
// root, in any namespace, is an S3 error; the root named root, in any
// namespace, is the operation's result. Any other root, or a body without
// one, is an error. The entire document must be well-formed, with no second
// root or non-whitespace text outside it. Operation-specific fields remain
// the caller's responsibility.
func S3ClassifyResultBody(body []byte, root string) (S3ResultBody, error) {
	decoder := xml.NewDecoder(bytes.NewReader(body))
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return S3ResultBody{}, errors.New("body has no XML root element")
		}
		if err != nil {
			return S3ResultBody{}, fmt.Errorf("body is not XML: %w", err)
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			if text, ok := token.(xml.CharData); ok && len(bytes.TrimSpace(text)) != 0 {
				return S3ResultBody{}, errors.New("text before XML root")
			}
			continue
		}
		var result S3ResultBody
		switch start.Name.Local {
		case "Error":
			var failure struct {
				Code    string `xml:"Code"`
				Message string `xml:"Message"`
			}
			if err := decoder.DecodeElement(&failure, &start); err != nil {
				return S3ResultBody{}, fmt.Errorf("S3 Error document: %w", err)
			}
			result = S3ResultBody{Error: true, Code: failure.Code, Message: failure.Message}
		case root:
			if err := decoder.Skip(); err != nil {
				return S3ResultBody{}, fmt.Errorf("incomplete result document: %w", err)
			}
		default:
			return S3ResultBody{}, fmt.Errorf("XML root %q is neither %s nor Error", start.Name.Local, root)
		}
		for {
			tail, err := decoder.Token()
			if errors.Is(err, io.EOF) {
				return result, nil
			}
			if err != nil {
				return S3ResultBody{}, fmt.Errorf("invalid XML suffix: %w", err)
			}
			switch value := tail.(type) {
			case xml.CharData:
				if len(bytes.TrimSpace(value)) == 0 {
					continue
				}
			case xml.Comment, xml.ProcInst:
				continue
			}
			return S3ResultBody{}, errors.New("content after XML root")
		}
	}
}
