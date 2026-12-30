package sts_web_identity_alg_none_accepted_test

import "fmt"

// answer is the status for a token, and the status of a read with the credentials if there
// are any.
type answer struct {
	Status, Read int
}

var (
	accepted = answer{200, 200}
	refused  = answer{Status: 403}
)

// judge returns the symptom that the gateway accepts the token without a signature.
func judge(a answer) ([]string, error) {
	switch a {
	case accepted:
		return []string{"a token without a signature gives credentials that work"}, nil
	case refused:
		return nil, nil
	}
	return nil, fmt.Errorf("the token without a signature: %+v", a)
}
