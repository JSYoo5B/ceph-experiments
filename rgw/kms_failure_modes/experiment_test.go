package kms_failure_modes

import (
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestKMSFailureModes uses gateways that take their encryption keys from Vault.
func TestKMSFailureModes(t *testing.T) {
	// The two parts share the cluster: the first one leaves Vault as it was, and the second
	// one has buckets and keys of its own.
	lab := harness.Start(t)
	vault := startVault(lab)
	kmsToken, sseS3Token := vault.createKMSKey(lab), vault.enableTransit(lab)
	g := startGateways(lab, vault, kmsToken, sseS3Token)
	t.Run("SSE-KMS reads without Vault", func(t *testing.T) { testReads(lab.In(t), vault, g, kmsToken) })
	t.Run("deletion of SSE-S3 buckets", func(t *testing.T) { testBucketDeletion(lab.In(t), vault, g) })
}

// testReads reads an encrypted object while Vault refuses the token of the gateway, and
// while the gateway cannot reach Vault.
func testReads(lab *harness.Lab, vault *kmsVault, g *gateways, kmsToken string) {
	// Given an object that is encrypted with a key of Vault, a plain one, and a second
	// gateway that does not trust Vault.
	listed := storeObjects(lab, g)
	requireIntact(lab.T, readEncrypted(lab, g, listed))

	// When Vault revokes the token of the gateway, and the gateway then gets another one
	// without a restart.
	vault.revokeToken(lab, kmsToken)
	withoutToken := readEncrypted(lab, g, listed)
	replaceKMSToken(lab, g, vault.createToken(lab, kmsPolicy))
	withNewToken := readEncrypted(lab, g, listed)

	// And when Vault leaves the network and comes back at the same address. Both gateways
	// still serve what needs no key.
	cut := disconnectVault(lab, vault)
	withoutVault := readEncrypted(lab, g, listed)
	requirePlainReads(lab, g.trusted, listed)
	requirePlainReads(lab, g.wrongCA, listed)
	reconnectVault(lab, vault, g, cut)
	withVault := readEncrypted(lab, g, listed)

	// Then a read fails while the gateway does not get the key, and returns the data again
	// as soon as it does.
	requireFailure(lab.T, withoutToken, http.StatusForbidden, "AccessDenied")
	requireIntact(lab.T, withNewToken)
	requireFailure(lab.T, withoutVault, http.StatusInternalServerError, anyCode)
	requireIntact(lab.T, withVault)
}

// testBucketDeletion deletes two buckets that have a key each: one key that the gateway may
// delete, and one that it may not. A deletion first marks the key as deletable.
func testBucketDeletion(lab *harness.Lab, vault *kmsVault, g *gateways) {
	// Given a bucket with default encryption, whose key the gateway may delete.
	const first, second = "tc-sse-s3-removed", "tc-sse-s3-orphan"
	firstKey := createEncryptedBucket(lab, vault, g, first)

	// When the bucket is deleted, and then a second one, whose key the gateway may not
	// delete. A key that stays does not change either for five seconds after the permission
	// returned, because its bucket no longer exists.
	deleteBucket(lab, g, first)
	permitted := vault.readKey(lab, firstKey)
	vault.requireControlKey(lab)
	if permitted.Retained {
		vault.removeKey(lab, firstKey)
	}

	secondKey := createEncryptedBucket(lab, vault, g, second)
	vault.permitKeyDeletion(lab, false)
	deleteBucket(lab, g, second)
	denied := vault.readKey(lab, secondKey)
	vault.requireControlKey(lab)
	vault.permitKeyDeletion(lab, true)
	vault.requireUnchanged(lab, secondKey, denied, 5*time.Second)
	vault.removeKey(lab, secondKey)
	vault.requireControlKey(lab)

	// Then the keys show whether this release asks Vault to delete the key of a bucket.
	// Both have to agree.
	with, without := permitted.fate(), denied.fate()
	switch {
	case with == "deleted" && without == "retained, delete refused",
		with == "retained, no delete sent" && without == "retained, no delete sent":
		lab.Observe("key after bucket deletion with permission", with)
		lab.Observe("key after bucket deletion without permission", without)
	default:
		lab.T.Fatalf("the keys of the two buckets do not agree: %q with permission, and %q without", with, without)
	}
}
