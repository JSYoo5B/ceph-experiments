package part_number_get_returns_ciphertext_test

import (
	"bytes"
	"fmt"
	"net/http"
)

// The contents of an answer.
const (
	part   = "the first part"
	object = "the whole object"
	other  = "other bytes"
)

// answer is the status, the length and the content of an answer to a read.
type answer struct {
	Status, Length int
	Content        string
}

func (a answer) success() bool {
	return a.Status == http.StatusOK || a.Status == http.StatusPartialContent
}

// observation has the answers to a read of the whole encrypted object and to reads of
// part 1 of both objects.
type observation struct {
	Whole, Plain, Encrypted answer
}

func content(body, first, second []byte) string {
	rest, found := bytes.CutPrefix(body, first)
	switch {
	case found && len(rest) == 0:
		return part
	case found && bytes.Equal(rest, second):
		return object
	}
	return other
}

// judge returns the symptom that the read of the encrypted part succeeds with other
// bytes. A release that does not know the parameter returns the whole object for both.
func judge(o observation) ([]string, error) {
	switch {
	case !o.Whole.success() || o.Whole.Content != object:
		return nil, fmt.Errorf("control not established: the whole encrypted object: %+v", o.Whole)
	case !o.Plain.success() || o.Plain.Content == other:
		return nil, fmt.Errorf("control not established: the part without encryption: %+v", o.Plain)
	case o.Encrypted.Status != o.Plain.Status || o.Encrypted.Length != o.Plain.Length:
		return nil, fmt.Errorf("the encrypted part: %+v, without encryption: %+v", o.Encrypted, o.Plain)
	case o.Encrypted.Content == other:
		return []string{"a read by part number returns an encrypted part without decryption"}, nil
	}
	return nil, nil
}
