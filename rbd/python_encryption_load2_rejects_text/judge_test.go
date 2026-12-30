package python_encryption_load2_rejects_text_test

import "fmt"

const (
	opened  = "opened"
	refused = "refused"
)

// observation has the results of encryption_load and encryption_load2. One, Two and Text have
// one, two and three passphrases as text, and Bytes has three as bytes.
type observation struct {
	Load, LoadWrong, Load2Wrong, One, Two, Bytes, Text string
}

// judge returns the symptom that the passphrases are refused as text.
func judge(o observation) ([]string, error) {
	switch o.Text {
	case refused:
		return []string{"encryption_load2 refuses right passphrases as text"}, nil
	case opened:
		return nil, nil
	}
	return nil, fmt.Errorf("three passphrases as text: %q", o.Text)
}
