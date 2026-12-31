package reclaim_closing_open

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
)

// sessionLog has the lines of the MDS log about the sessions of a client, in their order.
type sessionLog []string

var (
	sessionLine  = regexp.MustCompile(`client_session\(|_session_logged|journal_close_session|(add|remove)_session|duplicated session uuid|existing session|ESession`)
	requestClose = regexp.MustCompile(`handle_client_session client_session\(request_close\) from client\.(\d+)\b`)
	requestOpen  = regexp.MustCompile(`handle_client_session client_session\(request_open\) from client\.(\d+)\b`)
	closeLogged  = regexp.MustCompile(`_session_logged client\.(\d+) \S+ state_seq \d+ close \d+`)
	refusal      = regexp.MustCompile(`client session with duplicated session uuid '([^']*)' denied \(client\.(\d+) `)
)

// readSessionLog reads the log of the only MDS to its end.
func readSessionLog(lab *harness.Lab, client uint64) sessionLog {
	lab.T.Helper()
	daemons := lab.FS.MDSs()
	if len(daemons) != 1 {
		lab.T.Fatalf("condition not established: the filesystem has %d MDSs, want 1", len(daemons))
	}
	log, err := sessionLines(daemons[0], client)
	if err != nil {
		lab.T.Fatalf("the MDS log: %v", err)
	}
	for _, line := range log {
		lab.T.Logf("mds: %s", line)
	}
	return log
}

func sessionLines(mds *cephfs.MDS, client uint64) (found sessionLog, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	logs, err := mds.Logs(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, logs.Close()) }()
	entity := regexp.MustCompile(fmt.Sprintf(`client\.%d\b`, client))
	scanner := bufio.NewScanner(logs)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	for scanner.Scan() {
		if line := scanner.Text(); sessionLine.MatchString(line) && entity.MatchString(line) {
			found = append(found, line)
		}
	}
	return found, scanner.Err()
}

// index returns the index of the first line at or after from that re matches for the
// client, or -1.
func (l sessionLog) index(from int, re *regexp.Regexp, client uint64) int {
	for i := from; i < len(l); i++ {
		if m := re.FindStringSubmatch(l[i]); m != nil && m[len(m)-1] == fmt.Sprint(client) {
			return i
		}
	}
	return -1
}

// refusedAsDuplicate reports whether the MDS refused an open of the client with this UUID
// after the client had asked for the close of its session.
func (l sessionLog) refusedAsDuplicate(client uint64, uuid string) bool {
	closed := l.index(0, requestClose, client)
	if closed < 0 {
		return false
	}
	for _, line := range l[closed:] {
		if m := refusal.FindStringSubmatch(line); m != nil && m[1] == uuid && m[2] == fmt.Sprint(client) {
			return true
		}
	}
	return false
}

// openedAfterClose reports whether the MDS handled the open of the client twice: once while
// the close was pending and again after the close was in the journal.
func (l sessionLog) openedAfterClose(client uint64) bool {
	next := 0
	for _, step := range []*regexp.Regexp{requestClose, requestOpen, closeLogged, requestOpen} {
		i := l.index(next, step, client)
		if i < 0 {
			return false
		}
		next = i + 1
	}
	return true
}

// requireCloseRequest requires that the log covers the close, which shows that debug_mds
// had its effect.
func requireCloseRequest(t *testing.T, l sessionLog, client uint64) {
	t.Helper()
	if l.index(0, requestClose, client) < 0 {
		t.Fatalf("condition not established: the MDS log has no close request of client %d", client)
	}
}
