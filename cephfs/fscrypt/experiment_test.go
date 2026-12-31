package fscrypt

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestEncryptedDirectoryWithoutKey observes whether the kernel client and ceph-fuse have the
// fscrypt ioctls, and what a client without the key sees of an encrypted directory.
func TestEncryptedDirectoryWithoutKey(t *testing.T) {
	requireHost(t)
	lab := harness.Start(t)
	// Both share the cluster: each has directories and clients of its own, and none changes
	// the cluster.
	for _, path := range []string{kernelPath, fusePath} {
		t.Run(path, func(t *testing.T) {
			// Given client a with a mount of the filesystem and three empty directories. A
			// container without the privileges for a mount is refused.
			lab := lab.In(t)
			requireRefusedWithoutPrivileges(lab, path)
			a := mountClient(lab, path, "a")
			a.makeDirectories("nokey", "enc", "control")

			// When a asks for the policy of a directory that has none, then the answer shows
			// whether the client has the ioctls. Without them there is nothing else to observe.
			if !a.hasIoctls("enc") {
				a.unmount()
				lab.Observe(path+": fscrypt ioctls", "absent")
				return
			}

			// When a encrypts enc with a key and writes the same files to enc and to control,
			// which has no policy. Client b mounts the filesystem and does not have the key.
			key, wrongKey, files := newKey(t), newKey(t), newFiles(t)
			a.trySetPolicyOfUnknownKey("nokey")
			a.addKey(key)
			a.setPolicy("enc", key)
			a.requirePolicy("enc", key)
			enc, control := a.writeFiles("enc", files), a.writeFiles("control", files)
			keyed := a.requirePlain("enc", files)
			b := mountClient(lab, path, "b")
			b.requireKeyStatus(key, keyAbsent)
			b.requirePolicy("enc", key)

			// Then b sees no name, content or link target of enc, not even with a wrong key,
			// and the objects have none of it either. Everything of control is readable.
			locked := b.requireLocked("enc", files)
			b.checkMetadata(keyed, locked)
			b.requirePlain("control", files)
			b.addKey(wrongKey)
			b.requireKeyStatus(key, keyAbsent)
			b.requireLocked("enc", files)
			requireObjects(lab, enc, control, files)

			// The same is true for a once its key is removed, first while a file is open, and
			// after a new mount, until a adds the key again.
			a.removeKeyWhileOpen(key, "enc", files)
			a.requireLocked("enc", files)
			a.unmount()
			a.mount()
			a.requireLocked("enc", files)
			a.addKey(key)
			a.requirePlain("enc", files)

			// When a takes a snapshot of enc, then b sees the files in it locked too. Whether
			// b sees the name of the snapshot is the second observation.
			a.takeSnapshot("enc", "fscrypt-snapshot")
			a.requireOnlyEntry("enc/.snap", "fscrypt-snapshot")
			a.requirePlain("enc/.snap/fscrypt-snapshot", files)
			shown := b.onlyEntry("enc/.snap")
			b.requireLocked("enc/.snap/"+shown, files)
			snapshotName := "encrypted"
			if shown == "fscrypt-snapshot" {
				snapshotName = "plaintext"
			}
			b.checkSnapshotName(snapshotName)

			// Both observations need all of the above and a clean end.
			a.removeSnapshot("enc", "fscrypt-snapshot")
			a.removeKey(key)
			a.unmount()
			b.removeKey(wrongKey)
			b.unmount()
			lab.Observe(path+": fscrypt ioctls", "present")
			lab.Observe(path+": snapshot name without the key", snapshotName)
		})
	}
}
