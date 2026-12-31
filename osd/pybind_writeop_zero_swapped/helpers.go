package pybind_writeop_zero_swapped

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"path"
	"slices"
	"strconv"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const pool = "tc-zero"

// zeroProgram uses the Python binding, which is the subject of the experiment.
//
//go:embed zero_range.py
var zeroProgram string

// filler is every byte of an object before the call.
const filler = 0xaa

// writeObject writes an object of this size, which is named after the case.
func writeObject(lab *harness.Lab, size int) string {
	lab.T.Helper()
	name := path.Base(lab.T.Name())
	lab.Exec("sh", "-ec", `head -c "$2" /dev/zero | tr '\0' '\252' >/tmp/object && rados --pool "$0" put "$1" /tmp/object`, pool, name, strconv.Itoa(size))
	return name
}

func zeroRange(lab *harness.Lab, object string, offset, length int) {
	lab.T.Helper()
	lab.Python(zeroProgram, pool, object, strconv.Itoa(offset), strconv.Itoa(length))
}

// zeros is a range of zeros in an object.
type zeros struct{ Offset, Length int }

// readZeros returns the ranges of zeros in an object, which must have this size.
func readZeros(lab *harness.Lab, object string, size int) []zeros {
	lab.T.Helper()
	encoded := lab.Exec("sh", "-ec", `rados --pool "$0" get "$1" /tmp/object >/dev/null && base64 -w0 /tmp/object`, pool, object)
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		lab.T.Fatal(err)
	}
	if len(data) != size {
		lab.T.Fatalf("the object has %d bytes, want %d", len(data), size)
	}
	found, err := findZeros(data)
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("%s has zeros in %+v", object, found)
	return found
}

// findZeros returns the ranges of zeros in data. All other bytes must be the filler.
func findZeros(data []byte) ([]zeros, error) {
	var found []zeros
	for i, b := range data {
		switch {
		case b != 0 && b != filler:
			return nil, fmt.Errorf("the byte %d is %#x", i, b)
		case b != 0:
		case len(found) > 0 && found[len(found)-1].Offset+found[len(found)-1].Length == i:
			found[len(found)-1].Length++
		default:
			found = append(found, zeros{Offset: i, Length: 1})
		}
	}
	return found, nil
}

func requireZeros(t *testing.T, got []zeros, want ...zeros) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("control not established: the object has zeros in %+v, want %+v", got, want)
	}
}
