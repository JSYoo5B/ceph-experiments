package cephfs_retained_snapshot_full_pool_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"
	"syscall"
)

const (
	// retainedName is the subvolume of the case, in the default group, and
	// retainedSnapshot its snapshot.
	retainedName     = "retained-full"
	retainedSnapshot = "checkpoint"
	// retainedPayloadBytes is the size of the file the subvolume holds.
	retainedPayloadBytes = 256 << 10
	// snapshotLabel names the content the snapshot holds, liveLabel the
	// content the live incarnation holds after the snapshot.
	snapshotLabel = "snapshot-content"
	liveLabel     = "live-content"
)

// retainedPayload is the content written for label: the SHA-256 of the label
// repeated to retainedPayloadBytes, as the client script writes it.
func retainedPayload(label string) []byte {
	block := sha256.Sum256([]byte(label))
	return bytes.Repeat(block[:], retainedPayloadBytes/len(block))
}

// retainedDigest is the hex SHA-256 of the content written for label.
func retainedDigest(label string) string {
	sum := sha256.Sum256(retainedPayload(label))
	return hex.EncodeToString(sum[:])
}

// cephOutcome is the result of one ceph command: whether it succeeded, the
// errno and reason it reported otherwise, and its output.
type cephOutcome struct {
	OK            bool
	Errno, Reason string
	Out           string
}

func (o cephOutcome) String() string {
	if o.OK {
		return "ok"
	}
	return fmt.Sprintf("%s (%s)", o.Errno, o.Reason)
}

// fullRemovalTrigger records the initial command's exit and complete error
// output. The traceback can exceed the ordinary NativeFailure reason bound.
type fullRemovalTrigger struct {
	exitCode int
	stderr   string
}

func (r fullRemovalTrigger) verify() error {
	if r.exitCode == 0 {
		return fmt.Errorf("condition not established: the removal with retained snapshots succeeded while OSD_FULL was raised")
	}
	var wrapped, flushFrame bool
	for line := range strings.SplitSeq(r.stderr, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Error "):
			if reason, ok := strings.CutPrefix(line, "Error ENOSPC:"); ok && fullRemovalWriteOperation(strings.TrimSpace(reason)) {
				return nil
			}
			wrapped, flushFrame = strings.HasPrefix(line, "Error EINVAL: Traceback"), false
		case strings.HasPrefix(line, "Traceback ("):
			flushFrame = false
		case wrapped && strings.HasPrefix(line, `File "`) && strings.HasSuffix(line, ", in flush"):
			file, _, ok := strings.Cut(strings.TrimPrefix(line, `File "`), `", line `)
			flushFrame = flushFrame || ok && (file == "metadata_manager.py" || strings.HasSuffix(file, "/metadata_manager.py"))
		case wrapped && flushFrame && strings.HasPrefix(line, "cephfs.NoSpace: "):
			// The Python frame and exception must belong to the same
			// traceback. The CLI can print a chained outer exception too.
			detail := strings.TrimPrefix(line, "cephfs.NoSpace: ")
			operation, _, _ := strings.Cut(detail, ":")
			if fullRemovalWriteOperation(operation) {
				return nil
			}
		}
	}
	return fmt.Errorf("condition not established: the full-cluster removal did not report a descriptor write failing with no space (exit %d)", r.exitCode)
}

func fullRemovalWriteOperation(operation string) bool {
	return operation == "fsync failed" || operation == "error in write"
}

// fileSeen is what the client read of one file: errno 0 with its size and
// SHA-256, or the errno of the open or read.
type fileSeen struct {
	Errno  int    `json:"errno"`
	Size   int    `json:"size"`
	SHA256 string `json:"sha256"`
}

// metaSeen is the persisted subvolume metadata file (.meta) as the client
// parsed it, by section, or the errno of reading it.
type metaSeen struct {
	Errno    int                          `json:"errno"`
	Sections map[string]map[string]string `json:"sections"`
}

// dirSeen is a directory listing, or the errno of reading it.
type dirSeen struct {
	Errno int      `json:"errno"`
	Names []string `json:"names"`
}

func (d dirSeen) contains(live string) bool {
	return d.Errno == 0 && slices.Contains(d.Names, path.Base(live))
}

func (f fileSeen) validate() error {
	if f.Errno != 0 {
		return nil
	}
	if digest, err := hex.DecodeString(f.SHA256); err != nil || len(digest) != sha256.Size {
		return fmt.Errorf("unavailable observation: invalid file digest %q", f.SHA256)
	}
	return nil
}

// removalReport is what the case observed after the removal with retained
// snapshots failed on the full cluster and the thresholds were restored,
// and after the removal was retried. LivePath, SnapshotPath and the two
// digests are what the subvolume held before the removal.
type removalReport struct {
	Trigger                fullRemovalTrigger
	LivePath, SnapshotPath string
	LiveSHA, SnapshotSHA   string
	// Meta is the persisted metadata; Live and Snapshot are direct reads of
	// the file at the live and snapshot paths.
	Meta, RetryMeta metaSeen
	Base            dirSeen
	Info            cephOutcome
	Live, Snapshot  fileSeen
	// GetPath and SnapshotGetPath are the volumes interface's answers.
	GetPath, SnapshotGetPath cephOutcome
	// Retry is the second removal with retained snapshots.
	Retry cephOutcome
	// After a successful retry: the subvolume's state from info, the live
	// and snapshot getpath answers and the file read at the snapshot path
	// the volumes interface returned.
	RetryInfo                          cephOutcome
	RetryGetPath, RetrySnapshotGetPath cephOutcome
	RetrySnapshot                      fileSeen
}

// missingErrno is the errno a volumes call reports for a subvolume path that
// does not exist: the incarnation of a subvolume whose metadata names a gone
// path, or the live path of a snapshot-retained subvolume. Every failure a
// stage can turn into a verdict must be this errno; any other failure (a
// denied lookup, a timeout, a busy MGR) establishes neither the symptom nor
// its absence and fails the test.
const missingErrno = "ENOENT"

// unrelated returns the "another fault:" error of a command failure that is
// not the stage's expected missingErrno.
func unrelated(stage string, o cephOutcome) error {
	return fmt.Errorf("another fault: %s failed with %s, which is neither the expected answer nor %s", stage, o, missingErrno)
}

// judgeRemoval decides whether the failed removal left the subvolume
// inconsistent or unrecoverable. The contract is that a removal with
// retained snapshots that fails to persist its descriptor changes nothing:
// the metadata still names the live incarnation as complete, the
// incarnation and the snapshot keep their bytes and paths, and a retry
// retains the snapshot. It returns the symptoms of the defect, none for the
// contract, and an error starting with "another fault:" for a state that is
// neither, including a command or read that fails with another errno than
// the missing path that the stage expects.
func judgeRemoval(r removalReport) ([]string, error) {
	if err := r.Trigger.verify(); err != nil {
		return nil, err
	}
	enoent := int(syscall.ENOENT)
	if r.Meta.Errno != 0 {
		return nil, fmt.Errorf("another fault: the persisted metadata is unreadable after the thresholds were restored: errno %d", r.Meta.Errno)
	}
	global := r.Meta.Sections["GLOBAL"]
	if global["state"] != "complete" || global["path"] != r.LivePath {
		return nil, fmt.Errorf("another fault: the failed removal persisted state %q and path %q, want complete and %s", global["state"], global["path"], r.LivePath)
	}
	if global["version"] != "2" || global["type"] != "subvolume" || r.Base.Errno != 0 || !slices.Contains(r.Base.Names, ".meta") {
		return nil, fmt.Errorf("unavailable observation: expected a v2 subvolume and its metadata entry")
	}
	if r.Live.Errno == enoent && r.Base.contains(r.LivePath) || r.Live.Errno == 0 && !r.Base.contains(r.LivePath) {
		return nil, fmt.Errorf("another fault: live file and incarnation directory disagree")
	}
	if err := r.Snapshot.validate(); err != nil {
		return nil, err
	}
	var symptoms []string
	if !r.Info.OK {
		if r.Info.Errno != missingErrno {
			return nil, unrelated("info", r.Info)
		}
		symptoms = append(symptoms, "info failed: "+r.Info.String())
	} else {
		var info struct {
			State string
			Path  string
		}
		if json.Unmarshal([]byte(r.Info.Out), &info) != nil || info.State != "complete" || info.Path != r.LivePath {
			return nil, fmt.Errorf("unavailable observation: expected complete info at %s, got %q", r.LivePath, r.Info.Out)
		}
	}
	switch {
	case r.Live.Errno == enoent:
		symptoms = append(symptoms, fmt.Sprintf("the persisted metadata names %s as the complete live incarnation, but it is gone", r.LivePath))
	case r.Live.Errno != 0:
		return nil, fmt.Errorf("another fault: the live file is unreadable: errno %d", r.Live.Errno)
	case r.Live.SHA256 != r.LiveSHA:
		return nil, fmt.Errorf("another fault: the live file holds %s, want %s", r.Live.SHA256, r.LiveSHA)
	}
	switch path := strings.TrimSpace(r.GetPath.Out); {
	case !r.GetPath.OK && r.GetPath.Errno != missingErrno:
		return nil, unrelated("getpath", r.GetPath)
	case !r.GetPath.OK:
		symptoms = append(symptoms, "getpath failed: "+r.GetPath.String())
	case path != r.LivePath:
		return nil, fmt.Errorf("another fault: getpath returned %q, want %s", path, r.LivePath)
	}
	switch {
	case r.Snapshot.Errno == enoent:
		symptoms = append(symptoms, "the snapshot file is gone: errno 2")
	case r.Snapshot.Errno != 0:
		return nil, fmt.Errorf("another fault: the snapshot file is unreadable: errno %d", r.Snapshot.Errno)
	case r.Snapshot.SHA256 != r.SnapshotSHA:
		symptoms = append(symptoms, "the snapshot file changed: sha256 "+r.Snapshot.SHA256)
	}
	switch path := strings.TrimSpace(r.SnapshotGetPath.Out); {
	case !r.SnapshotGetPath.OK && r.SnapshotGetPath.Errno != missingErrno:
		return nil, unrelated("snapshot getpath", r.SnapshotGetPath)
	case !r.SnapshotGetPath.OK:
		symptoms = append(symptoms, "snapshot getpath failed: "+r.SnapshotGetPath.String())
	case path != r.SnapshotPath:
		return nil, fmt.Errorf("another fault: snapshot getpath returned %q, want %s", path, r.SnapshotPath)
	}
	switch {
	case !r.Retry.OK && r.Retry.Errno != missingErrno:
		return nil, unrelated("the retried removal", r.Retry)
	case !r.Retry.OK:
		return append(symptoms, "the retried removal failed: "+r.Retry.String()), nil
	}
	switch {
	case !r.RetryInfo.OK && r.RetryInfo.Errno != missingErrno:
		return nil, unrelated("info after the retry", r.RetryInfo)
	case !r.RetryInfo.OK:
		symptoms = append(symptoms, "after the retry info failed: "+r.RetryInfo.String())
	default:
		var info struct {
			State string `json:"state"`
		}
		if err := json.Unmarshal([]byte(r.RetryInfo.Out), &info); err != nil || strings.TrimSpace(info.State) == "" {
			return nil, fmt.Errorf("unavailable observation: unreadable state in info after the retry: %q", r.RetryInfo.Out)
		}
		if info.State != "snapshot-retained" {
			symptoms = append(symptoms, fmt.Sprintf("after the retry the subvolume is not snapshot-retained: state %q", info.State))
		}
	}
	switch {
	case r.RetryGetPath.OK && strings.TrimSpace(r.RetryGetPath.Out) == "":
		return nil, fmt.Errorf("unavailable observation: empty retry live path")
	case r.RetryGetPath.OK:
		symptoms = append(symptoms, "after the retry getpath still returns a live incarnation")
	case r.RetryGetPath.Errno != missingErrno:
		return nil, unrelated("getpath after the retry", r.RetryGetPath)
	}
	if r.RetrySnapshotGetPath.OK {
		if strings.TrimSpace(r.RetrySnapshotGetPath.Out) == "" {
			return nil, fmt.Errorf("unavailable observation: empty retry snapshot path")
		}
		if err := r.RetrySnapshot.validate(); err != nil {
			return nil, err
		}
		global := r.RetryMeta.Sections["GLOBAL"]
		live, ok := global["path"]
		if r.RetryMeta.Errno != 0 || !ok || global["version"] != "2" || global["type"] != "subvolume" || global["state"] == "" {
			return nil, fmt.Errorf("unavailable observation: incomplete metadata after retry")
		}
		if live != "" || global["state"] != "snapshot-retained" {
			symptoms = append(symptoms, "retry did not persist snapshot-retained metadata with an empty path")
		}
	}
	switch path := strings.TrimSpace(r.RetrySnapshotGetPath.Out); {
	case !r.RetrySnapshotGetPath.OK && r.RetrySnapshotGetPath.Errno != missingErrno:
		return nil, unrelated("snapshot getpath after the retry", r.RetrySnapshotGetPath)
	case !r.RetrySnapshotGetPath.OK:
		symptoms = append(symptoms, "after the retry snapshot getpath failed: "+r.RetrySnapshotGetPath.String())
	case r.RetrySnapshot.Errno == enoent:
		symptoms = append(symptoms, "after the retry the snapshot file is gone: errno 2")
	case r.RetrySnapshot.Errno != 0:
		return nil, fmt.Errorf("another fault: after the retry the snapshot file is unreadable: errno %d", r.RetrySnapshot.Errno)
	case path != r.SnapshotPath:
		symptoms = append(symptoms, fmt.Sprintf("after the retry snapshot getpath returned %q, want %s", path, r.SnapshotPath))
	case r.RetrySnapshot.SHA256 != r.SnapshotSHA:
		symptoms = append(symptoms, "after the retry the snapshot file changed: sha256 "+r.RetrySnapshot.SHA256)
	}
	return symptoms, nil
}
