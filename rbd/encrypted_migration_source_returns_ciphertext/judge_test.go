package encrypted_migration_source_returns_ciphertext_test

import "fmt"

// The contents that a read can return: the data, bytes of the encrypted image, or
// something else.
const plaintext, raw, other = "plaintext", "raw", "other"

// read is what a read returned. Offset is the place of raw bytes in the encrypted
// image.
type read struct {
	Content string
	Offset  int64
}

// observation has the size of the encryption header, and what the reads returned from
// the original image and from the new one after the preparation and after the end of
// the migration.
type observation struct {
	Header                      int64
	Source, Prepared, Committed read
}

// judge returns the symptom that the read during the migration is not decrypted.
func judge(o observation) ([]string, error) {
	switch {
	case o.Header <= 0:
		return nil, fmt.Errorf("condition not established: the image has no encryption header")
	case o.Source.Content != plaintext || o.Committed.Content != plaintext:
		return nil, fmt.Errorf("control not established: %+v", o)
	case o.Prepared.Content == raw:
		return []string{"a read of an encrypted image during its migration returns encrypted bytes"}, nil
	case o.Prepared.Content != plaintext:
		return nil, fmt.Errorf("the read during the migration returned %s data", o.Prepared.Content)
	}
	return nil, nil
}
