package encrypted_multipart_transition

import (
	"bytes"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type transitionCase struct {
	bucket, key string
	encrypted   bool
	// classAfter is the storage class after a pass that moves the objects under move/.
	classAfter string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestEncryptedMultipartTransition reads a multipart object after lifecycle moved it to
// another pool.
func TestEncryptedMultipartTransition(t *testing.T) {
	// The cases share the cluster: each has a bucket with a lifecycle rule of its own, and
	// none changes the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]transitionCase{
		"a plaintext object moves": {
			bucket: "tc-plain-moved", key: "move/object", encrypted: false, classAfter: "COLD",
			reproducesOnAffected: false,
		},
		"an encrypted object stays": {
			bucket: "tc-encrypted-kept", key: "keep/object", encrypted: true, classAfter: "STANDARD",
			reproducesOnAffected: false,
		},
		"an encrypted object moves": {
			bucket: "tc-encrypted-moved", key: "move/object", encrypted: true, classAfter: "COLD",
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testTransition(lab.In(t), c) })
	}
}

func testTransition(lab *harness.Lab, c transitionCase) {
	// Given an object of two parts in STANDARD. The first part is 3071 bytes longer than
	// 5 MiB, so it ends inside an encrypted chunk of 4 KiB. The parts have different bytes.
	// Two reads return them: one of the whole object, and one from 32 bytes before the
	// second part to 128 bytes into it. A small plaintext object under move/ shows whether the
	// lifecycle pass handles the bucket.
	const firstPart = 5<<20 + 3071
	parts := [][]byte{bytes.Repeat([]byte("abc123XY"), firstPart/8+1)[:firstPart], bytes.Repeat([]byte("different"), 9000)}
	data := bytes.Join(parts, nil)
	whole, boundary := wholeObject(data), byteRange(data, firstPart-32, firstPart+128)
	lab.OwnBuckets(c.bucket)
	o := object{bucket: c.bucket, key: c.key}
	if c.encrypted {
		o.encryption = newCustomerKey(lab.T)
	}
	witness := object{bucket: c.bucket, key: "move/witness"}
	upload(lab, witness, [][]byte{[]byte("witness")})
	upload(lab, o, parts)
	requireClass(lab, o, "STANDARD")
	requireExact(lab.T, read(lab, o, whole), read(lab, o, boundary))

	// When a lifecycle pass moves the objects under move/ to the pool of the class COLD.
	moveToClass(lab, c.bucket, "move/", "COLD")
	requireClass(lab, witness, "COLD")
	requireClass(lab, o, c.classAfter)

	// Then both reads still return the data. The defect is reproduced if one of them is
	// complete, but has other bytes, because the gateway decrypts both parts as one.
	gotWhole, gotBoundary := read(lab, o, whole), read(lab, o, boundary)
	if !c.reproducesOnAffected {
		requireExact(lab.T, gotWhole, gotBoundary)
		return
	}
	switch {
	case gotWhole.exact() && gotBoundary.exact():
		lab.NotReproduced()
	case gotWhole.complete() && gotBoundary.complete():
		lab.Reproduced("a complete read of the moved object returns other bytes than the upload had")
	default:
		lab.T.Fatalf("a read of the moved object is not complete: %v; %v", gotWhole, gotBoundary)
	}
}
