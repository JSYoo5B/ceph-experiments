package group_snap_late_complete

import (
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// sendRecordProgram sends a record to the OSD without the other steps of a creation.
//
//go:embed send_group_snapshot_record.py
var sendRecordProgram string

// record is the key and the value of a snapshot in the header of its group.
type record struct{ Key, Value string }

// decodeRecord returns the ID and the name in the value of a record, and whether its state
// is COMPLETE. The value has six bytes of versions and length, two strings and the state.
func decodeRecord(value string) (id, name string, complete bool, err error) {
	rest := []byte(value)
	if len(rest) < 6 {
		return "", "", false, errors.New("the record is too short")
	}
	rest = rest[6:]
	for _, field := range []*string{&id, &name} {
		if *field, rest, err = cutString(rest); err != nil {
			return "", "", false, err
		}
	}
	if len(rest) == 0 {
		return "", "", false, errors.New("the record has no state")
	}
	return id, name, rest[0] == 1, nil
}

// cutString returns the string at the start of data, which follows its length, and the rest.
func cutString(data []byte) (string, []byte, error) {
	if len(data) < 4 {
		return "", nil, errors.New("a string has no length")
	}
	length, data := binary.LittleEndian.Uint32(data), data[4:]
	if uint64(length) > uint64(len(data)) {
		return "", nil, fmt.Errorf("a string has %d of %d bytes", len(data), length)
	}
	return string(data[:length]), data[length:], nil
}

// sendRecord sends the record to the header of the group and returns the status of the OSD.
func sendRecord(lab *harness.Lab, group string, r record) int {
	lab.T.Helper()
	status := harness.Decode[int](lab.T, lab.Python(sendRecordProgram, pool, headerObject(lab, group), hex.EncodeToString([]byte(r.Value))))
	lab.T.Logf("the record %s has the status %d", r.Key, status)
	return status
}

// readCompleteRecord returns the record of a snapshot, which must be COMPLETE and have a
// place in the order.
func readCompleteRecord(lab *harness.Lab, group, snapshot string) record {
	lab.T.Helper()
	header := readHeader(lab, group)
	for key, value := range header {
		if !strings.HasPrefix(key, "snapshot_") {
			continue
		}
		id, name, complete, err := decodeRecord(value)
		if err != nil {
			lab.T.Fatalf("%s: %v: %q", key, err, value)
		}
		if name != snapshot {
			continue
		}
		if key != "snapshot_"+id || !complete || header["snap_order_"+id] == "" {
			lab.T.Fatalf("condition not established: the snapshot %s is not complete: %+q", snapshot, header)
		}
		return record{Key: key, Value: value}
	}
	lab.T.Fatalf("condition not established: the group has no snapshot %s: %+q", snapshot, header)
	return record{}
}

func readHeader(lab *harness.Lab, group string) map[string]string {
	lab.T.Helper()
	object, header := headerObject(lab, group), map[string]string{}
	for _, key := range strings.Fields(lab.Exec("rados", "--pool", pool, "listomapkeys", object)) {
		header[key] = readOmap(lab, object, key)
	}
	return header
}

// headerObject returns the name of the RADOS object with the snapshots of the group.
func headerObject(lab *harness.Lab, group string) string {
	lab.T.Helper()
	id, _, err := cutString([]byte(readOmap(lab, "rbd_group_directory", "name_"+path.Base(group))))
	if err != nil {
		lab.T.Fatalf("the ID of the group %s: %v", group, err)
	}
	return "rbd_group_header." + id
}

func readOmap(lab *harness.Lab, object, key string) string {
	lab.T.Helper()
	encoded := lab.Exec("sh", "-c", `rados --pool "$0" getomapval "$1" "$2" /tmp/omap-value >/dev/null && base64 -w0 /tmp/omap-value`, pool, object, key)
	value, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		lab.T.Fatalf("%s of %s: %v: %s", key, object, err, encoded)
	}
	return string(value)
}

func requireAccepted(t *testing.T, status int) {
	t.Helper()
	if status != 0 {
		t.Fatalf("control not established: the record of an existing snapshot has the status %d", status)
	}
}
