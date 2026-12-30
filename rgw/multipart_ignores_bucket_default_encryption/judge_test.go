package multipart_ignores_bucket_default_encryption_test

import "fmt"

// state is how an object is stored.
type state struct {
	// Algorithm and Key are what the gateway reports, empty without encryption.
	Algorithm, Key string
	// PlainText reports whether RADOS has the text of the object.
	PlainText bool
}

var (
	encrypted = state{Algorithm: "aws:kms", Key: "tc-key"}
	plain     = state{PlainText: true}
)

// judge returns the symptom that the object is not encrypted. The report of the
// gateway and the data in RADOS must agree.
func judge(multipart state) ([]string, error) {
	switch multipart {
	case plain:
		return []string{"the object of a multipart upload is stored as plain text"}, nil
	case encrypted:
		return nil, nil
	}
	return nil, fmt.Errorf("the object is neither plain text nor encrypted: %+v", multipart)
}
