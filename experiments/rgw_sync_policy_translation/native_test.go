package rgw_sync_policy_translation_test

import (
	"context"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	ceph "github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/testcontainers/testcontainers-go"
)

func TestMultiClusterRGWSyncTranslationFiltering(t *testing.T) {
	image := experiment.Image(t)
	runSyncTranslation(t, image, "bridge")
}

func TestHostNetworkMultiClusterRGWSyncTranslationFiltering(t *testing.T) {
	image := experiment.Image(t)
	runSyncTranslation(t, image, "host", ceph.WithHostNetwork())
}

// runSyncTranslation evaluates both defects in one realm, each with its own
// buckets and sync group.
func runSyncTranslation(t *testing.T, image, network string, opts ...testcontainers.ContainerCustomizer) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Minute)
	defer cancel()
	f := newSyncFixture(t, ctx, image, opts...)
	t.Run("priority_tags_owner_class", func(t *testing.T) { runPriority(t, ctx, f, image, network) })
	t.Run("ordinary_user_denial_grant", func(t *testing.T) { runUserMode(t, ctx, f, image, network) })
}
