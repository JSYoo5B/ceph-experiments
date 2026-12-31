package part_number_get_returns_ciphertext

import (
	"bytes"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestReadPartOfEncryptedObject reads the first part of an encrypted object by its number.
func TestReadPartOfEncryptedObject(t *testing.T) {
	// Given the same parts of 5 MiB and 1 KiB in an object without encryption and in one with
	// a customer key (SSE-C). The encrypted object can be read as a whole. A read of part 1
	// of the other one returns the part, or the whole object if the version ignores the
	// number.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	key := newCustomerKey(t)
	u := parts{first: bytes.Repeat([]byte("first part 16 b\n"), 5<<16), second: bytes.Repeat([]byte("last"), 256)}
	upload(lab, "plain", nil, u)
	upload(lab, "encrypted", key, u)
	requireWhole(t, read(lab, "encrypted", key, u))
	plain := read(lab, "plain?partNumber=1", nil, u)
	requireData(t, plain)

	// When part 1 of the encrypted object is read with its key.
	encrypted := read(lab, "encrypted?partNumber=1", key, u)

	// Then the answer is the same as without encryption. The defect is reproduced if it has
	// the same status and length, but the stored bytes instead of the data.
	switch {
	case encrypted.Status == plain.Status && encrypted.Length == plain.Length && encrypted.Content == other:
		lab.Reproduced("a read by part number returns an encrypted part without decryption")
	case encrypted == plain:
		lab.NotReproduced()
	default:
		t.Fatalf("the read of the encrypted part is neither right nor lacks only the decryption: %+v, without encryption %+v", encrypted, plain)
	}
}
