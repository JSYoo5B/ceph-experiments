package encrypted_clone_flatten_test

import (
	"fmt"
	"strings"
)

func validProof(output, phase, fsid string, poolID int64) bool {
	return output == fmt.Sprintf("verified %s %s %d", phase, fsid, poolID)
}

// cloneIDs are the IDs of the parent and the clone when they were created.
type cloneIDs struct{ parent, child string }

// preparedIDs reads the output of the prepare phase: its proof and a line with
// the two IDs.
func preparedIDs(output, fsid string, poolID int64) (cloneIDs, error) {
	proof, line, _ := strings.Cut(output, "\n")
	ids := strings.Fields(line)
	if !validProof(proof, "prepare", fsid, poolID) || len(ids) != 2 || line != ids[0]+" "+ids[1] || ids[0] == ids[1] {
		return cloneIDs{}, fmt.Errorf("missing prepare proof or image IDs: %q", output)
	}
	return cloneIDs{ids[0], ids[1]}, nil
}
