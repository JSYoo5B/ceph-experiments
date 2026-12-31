package readdir_after_snapdiff

import (
	"fmt"
	"strings"
)

// dirEntry is one entry of a libcephfs listing: its name and the position that the client
// gives as the next one (d_off).
type dirEntry struct {
	Name string `json:"name"`
	Next uint64 `json:"next"`
}

// A libcephfs directory position has a count in its low 28 bits and, above them, either a
// dentry hash or a fragment. The client marks a hash-ordered position by setting all eight
// bits above the 24 of the hash, which no fragment has. Without the marker the same bits
// name the fragment that the entry was read from, and two entries of one fragment have the
// same value there whatever the hashes of their names are.
const (
	positionCountBits = 28
	positionHashBits  = 24
	positionHashOrder = uint64(0xFF) << (positionCountBits + positionHashBits)
)

// hashOrdered reports whether the position has the marker of a hash-ordered listing. Only
// then is hash a dentry hash.
func (e dirEntry) hashOrdered() bool { return e.Next&positionHashOrder == positionHashOrder }

// hash is the 24 bits above the count: the dentry hash of a hash-ordered position, and the
// fragment of any other.
func (e dirEntry) hash() uint64 { return e.Next >> positionCountBits & (1<<positionHashBits - 1) }

// checkHashes returns an error unless the listing has two names whose dentry hashes are the
// same or not. With the same hash, the changed name must be the second one.
func checkHashes(entries []dirEntry, same bool, changed string) error {
	switch {
	case len(entries) != 2:
		return fmt.Errorf("the listing does not have two names: %s", positions(entries))
	case !entries[0].hashOrdered() || !entries[1].hashOrdered():
		return fmt.Errorf("the positions name fragments and not dentry hashes: %s", positions(entries))
	case (entries[0].hash() == entries[1].hash()) != same:
		return fmt.Errorf("the two names have the same hash: %t, want %t: %s", !same, same, positions(entries))
	case same && entries[1].Name != changed:
		return fmt.Errorf("the changed name %s is not the second of its hash: %s", changed, positions(entries))
	}
	return nil
}

// positions prints each entry with its next position: the hash (or, in a position without
// the marker, the fragment, shown as "frag") and the count, and the value as the client gave
// it.
func positions(entries []dirEntry) string {
	parts := make([]string, len(entries))
	for i, e := range entries {
		kind := "frag "
		if e.hashOrdered() {
			kind = ""
		}
		parts[i] = fmt.Sprintf("%s->%s%06x+%d (raw %#x)", e.Name, kind, e.hash(), e.Next&(1<<positionCountBits-1), e.Next)
	}
	return "[" + strings.Join(parts, " ") + "]"
}
