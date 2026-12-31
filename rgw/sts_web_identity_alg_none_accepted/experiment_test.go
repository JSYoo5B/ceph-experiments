package sts_web_identity_alg_none_accepted

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestUnsignedToken asks for the credentials of a role with a token that has no signature.
func TestUnsignedToken(t *testing.T) {
	// Given a role that trusts one subject of an OpenID Connect provider and may read an
	// object. A signed token gives credentials that work, and one with the signature of
	// another token is refused.
	lab := harness.Start(t)
	owner := createOwner(lab)
	putObject(lab, owner)
	provider := startProvider(lab)
	role := createRole(lab, owner, provider, "tc-subject")
	signed := provider.token(t, "RS256", "tc-subject")
	forged := replaceSignature(signed, provider.token(t, "RS256", "tc-other"))
	requireAnswer(t, "a signed token", assumeAndRead(lab, role, signed), accepted)
	requireAnswer(t, "a token with a wrong signature", assumeAndRead(lab, role, forged), refused)

	// When a token with the same claims names the algorithm none and has no signature.
	got := assumeAndRead(lab, role, provider.token(t, "none", "tc-subject"))

	// Then the gateway refuses it. The defect is reproduced if it gives credentials that read
	// the object.
	switch got {
	case accepted:
		lab.Reproduced("a token without a signature gives credentials that work")
	case refused:
		lab.NotReproduced()
	default:
		t.Fatalf("the token without a signature neither is refused nor gives credentials that work: %+v", got)
	}
}
