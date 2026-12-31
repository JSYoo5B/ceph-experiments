package fscrypt

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"fmt"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

//go:embed fscrypt_ioctl.py
var fscryptIoctlProgram string

// Values of FS_IOC_GET_ENCRYPTION_KEY_STATUS, and a flag of FS_IOC_REMOVE_ENCRYPTION_KEY.
const (
	keyAbsent              = 1
	keyPresent             = 2
	keyIncompletelyRemoved = 3
	removalFilesBusy       = 1
)

// answer is what a program prints that only has an errno to tell.
type answer struct {
	Errno int `json:"errno"`
}

// masterKey is a raw key and, once a client has added it, its identifier, a hash of the key.
type masterKey struct {
	raw        []byte
	identifier string
}

func newKey(t *testing.T) *masterKey {
	return &masterKey{raw: randomBytes(t, 64)}
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

// ioctl calls one fscrypt ioctl through the mount of the client.
func ioctl[T any](c *client, command, path string, args ...string) T {
	c.lab.T.Helper()
	return harness.Decode[T](c.lab.T, c.python(fscryptIoctlProgram, append([]string{command, c.path, path}, args...)...))
}

// policy is the encryption policy of a directory. Version 2 with the contents mode 1
// (AES-256-XTS), the filenames mode 4 (AES-256-CTS) and the flags 3 (names padded to 32 bytes)
// is the one that fscrypt_ioctl.py sets.
type policy struct {
	Errno      int    `json:"errno"`
	Version    int    `json:"version"`
	Contents   int    `json:"contents"`
	Filenames  int    `json:"filenames"`
	Flags      int    `json:"flags"`
	Identifier string `json:"identifier"`
}

// hasIoctls asks for the policy of an empty directory without one and reports whether the
// client has the fscrypt ioctls.
func (c *client) hasIoctls(directory string) bool {
	c.lab.T.Helper()
	got := ioctl[policy](c, "getpolicy", c.at(directory))
	c.lab.T.Logf("%s client: errno %d for the policy of a directory without one", c.path, got.Errno)
	supported, err := policySupport(c.path, c.release, got.Errno, c.reference)
	if err != nil {
		c.lab.T.Fatal(err)
	}
	return supported
}

// policySupport tells from the errno of the policy query on an empty directory whether the
// client has the fscrypt ioctls. ENODATA (no policy) means that it has them. ENOTTY and
// EOPNOTSUPP come from a client without fscrypt, and EINVAL and ENOSYS from a ceph-fuse that
// does not know the ioctl. The kernel client must have them, and any other errno is an error.
// A reference client must give its established answer: even a successful query on an old
// ceph-fuse would be a change of behavior.
func policySupport(path, release string, errno int, reference bool) (bool, error) {
	if reference {
		want := errnoENODATA
		if path == fusePath && release != "21.2.0" {
			want = errnoENOTTY
		}
		if errno != want {
			return false, fmt.Errorf("%s %s: errno %d for the policy of an empty directory, want %d", path, release, errno, want)
		}
		return errno == errnoENODATA, nil
	}
	switch errno {
	case errnoENODATA:
		return true, nil
	case errnoENOTTY, errnoEOPNOTSUPP, errnoEINVAL, errnoENOSYS:
		if path == fusePath {
			return false, nil
		}
	}
	return false, fmt.Errorf("%s %s: errno %d for the policy of an empty directory", path, release, errno)
}

// trySetPolicyOfUnknownKey sets a policy for a key that nobody has added. A reference client
// accepts it, because its container is privileged.
func (c *client) trySetPolicyOfUnknownKey(directory string) {
	c.lab.T.Helper()
	got := ioctl[answer](c, "setpolicy", c.at(directory), hex.EncodeToString(randomBytes(c.lab.T, 16)))
	c.lab.T.Logf("policy for a key that was never added: errno %d", got.Errno)
	if c.reference && got.Errno != 0 {
		c.lab.T.Fatalf("policy for a key that was never added: errno %d, want none", got.Errno)
	}
}

func (c *client) setPolicy(directory string, key *masterKey) {
	c.lab.T.Helper()
	if got := ioctl[answer](c, "setpolicy", c.at(directory), key.identifier); got.Errno != 0 {
		c.lab.T.Fatalf("client %s sets the policy of %s: errno %d", c.name, directory, got.Errno)
	}
}

func (c *client) requirePolicy(directory string, key *masterKey) {
	c.lab.T.Helper()
	want := policy{Version: 2, Contents: 1, Filenames: 4, Flags: 3, Identifier: key.identifier}
	if got := ioctl[policy](c, "getpolicy", c.at(directory)); got != want {
		c.lab.T.Fatalf("client %s reads the policy %+v of %s, want %+v", c.name, got, directory, want)
	}
}

// addKey adds the key to the mount and requires that it is present then. The key must get the
// same identifier each time. The program reads it from its standard input.
func (c *client) addKey(key *masterKey) {
	c.lab.T.Helper()
	input := ceph.NewNativeInput()
	go func() {
		_ = input.Write(c.lab.Ctx, key.raw)
		_ = input.Close()
	}()
	result, err := c.lab.Cluster.RunNativeCommand(c.lab.Ctx, c.container, ceph.NativeCommand{
		Argv:  []string{"python3", "-c", fscryptIoctlProgram, "addkey", c.path, mountPoint},
		Input: input, MaxInput: len(key.raw),
		Timeout: 2 * time.Minute, MaxStdout: 64 << 10, MaxStderr: 64 << 10, Label: "add a master key",
	})
	if err != nil || result.ExitCode != 0 {
		c.lab.T.Fatalf("client %s adds a key: exit=%d err=%v stderr=%.2048s", c.name, result.ExitCode, err, result.Stderr)
	}
	added := harness.Decode[struct {
		Errno      int    `json:"errno"`
		Identifier string `json:"identifier"`
	}](c.lab.T, string(result.Stdout))
	if added.Errno != 0 || len(added.Identifier) != 32 || (key.identifier != "" && added.Identifier != key.identifier) {
		c.lab.T.Fatalf("client %s adds a key: %+v, want the identifier %q or a new one", c.name, added, key.identifier)
	}
	key.identifier = added.Identifier
	c.requireKeyStatus(key, keyPresent)
}

func (c *client) keyStatus(key *masterKey) int {
	c.lab.T.Helper()
	got := ioctl[struct {
		Errno  int `json:"errno"`
		Status int `json:"status"`
	}](c, "keystatus", mountPoint, key.identifier)
	if got.Errno != 0 {
		c.lab.T.Fatalf("client %s asks for the status of a key: errno %d", c.name, got.Errno)
	}
	return got.Status
}

func (c *client) requireKeyStatus(key *masterKey, want int) {
	c.lab.T.Helper()
	if got := c.keyStatus(key); got != want {
		c.lab.T.Fatalf("client %s: the key %s has the status %d, want %d", c.name, key.identifier, got, want)
	}
}

// removal is what the client answers when a key is removed while a file is open.
type removal struct {
	Before      string `json:"before"`
	RemoveErrno int    `json:"remove_errno"`
	RemoveFlags *int   `json:"remove_flags"`
	BusyStatus  int    `json:"busy_status"`
	Held        string `json:"held"`
	HeldErrno   int    `json:"held_errno"`
	OtherErrno  int    `json:"other_errno"`
	FinalErrno  int    `json:"final_errno"`
	FinalFlags  *int   `json:"final_flags"`
	FinalStatus int    `json:"final_status"`
	ReopenErrno int    `json:"reopen_errno"`
}

// isExpected reports whether the first removal left the key incompletely removed, because of
// the open file, which stayed readable while the other file did not open, and whether the key
// was gone after the file was closed. Then the file does not open either: ENOENT if its name no
// longer resolves, ENOKEY if it does.
func (r removal) isExpected(content []byte) bool {
	return r.Before == hex.EncodeToString(content) && r.RemoveErrno == 0 &&
		r.RemoveFlags != nil && *r.RemoveFlags&removalFilesBusy != 0 && r.BusyStatus == keyIncompletelyRemoved &&
		r.HeldErrno == 0 && r.Held == r.Before && r.OtherErrno == errnoENOKEY &&
		r.FinalStatus == keyAbsent && (r.ReopenErrno == errnoENOENT || r.ReopenErrno == errnoENOKEY)
}

// removeKeyWhileOpen removes the key while the first file is open, and again after it is
// closed.
func (c *client) removeKeyWhileOpen(key *masterKey, directory string, f files) {
	c.lab.T.Helper()
	got := ioctl[removal](c, "removekey-while-open", mountPoint, key.identifier, c.at(directory)+"/"+f.first, c.at(directory)+"/"+f.second)
	c.lab.T.Logf("removal with an open file: errno %d, flags %s, status %d; the open file has the same content: %t, errno %d; the other file: errno %d; removal after the close: errno %d, flags %s, status %d; the file again: errno %d",
		got.RemoveErrno, flags(got.RemoveFlags), got.BusyStatus, got.Held == hex.EncodeToString(f.content), got.HeldErrno,
		got.OtherErrno, got.FinalErrno, flags(got.FinalFlags), got.FinalStatus, got.ReopenErrno)
	if !got.isExpected(f.content) {
		c.lab.T.Fatal("the removal of the key with an open file did not go as expected")
	}
}

func flags(p *int) string {
	if p == nil {
		return "none"
	}
	return fmt.Sprint(*p)
}

// removeKey removes a key at the end. A key whose inodes the client still has in its cache
// stays incompletely removed until the unmount.
func (c *client) removeKey(key *masterKey) {
	c.lab.T.Helper()
	removed := ioctl[answer](c, "removekey", mountPoint, key.identifier)
	status := c.keyStatus(key)
	if removed.Errno != 0 || (status != keyAbsent && status != keyIncompletelyRemoved) {
		c.lab.T.Fatalf("client %s removes the key %s: errno %d, then the status %d", c.name, key.identifier, removed.Errno, status)
	}
	c.lab.T.Logf("client %s: key status %d after the removal", c.name, status)
}
