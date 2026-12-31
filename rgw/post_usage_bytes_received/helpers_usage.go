package post_usage_bytes_received

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// The usage log's names of the operations the experiment reads.
const (
	categoryCreateBucket = "create_bucket"
	categoryPut          = "put_obj"
	categoryPost         = "post_obj"
)

// usageCounters is what the usage log holds for one category of operations
// on one bucket: the bytes the gateway sent and received, and the operations
// it counted and counted as successful.
type usageCounters struct {
	Sent, Received, Ops, Successful uint64
}

// bucketUsage is the usage log of one user's bucket, per category.
type bucketUsage map[string]usageCounters

// parseUsage reads a "usage show" report with its log entries, for the one
// user the report was asked for, and returns the counters of bucket per
// category. The usage log keeps one record per bucket and hour, so the
// records of bucket are added up.
//
// The report must carry its entry list, which is empty before the first
// flush but not absent or null. Every user of the list must be the user asked
// for, and every record must name its bucket and carry its category list.
// A category must have a name and all four counters: a counter that is
// missing or null is not a zero. A category named twice in one record is an
// error.
func parseUsage(report []byte, user, bucket string) (bucketUsage, error) {
	type category struct {
		Category   *string `json:"category"`
		Sent       *uint64 `json:"bytes_sent"`
		Received   *uint64 `json:"bytes_received"`
		Ops        *uint64 `json:"ops"`
		Successful *uint64 `json:"successful_ops"`
	}
	var raw struct {
		Entries *[]struct {
			User    *string `json:"user"`
			Buckets *[]struct {
				Bucket     *string     `json:"bucket"`
				Categories *[]category `json:"categories"`
			} `json:"buckets"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(report, &raw); err != nil {
		return nil, fmt.Errorf("usage log: %w", err)
	}
	if user == "" || bucket == "" {
		return nil, fmt.Errorf("usage log: no user or no bucket to read")
	}
	if raw.Entries == nil {
		return nil, fmt.Errorf("usage log: the entry list is missing")
	}
	usage := bucketUsage{}
	for _, entry := range *raw.Entries {
		if entry.User == nil || *entry.User != user {
			return nil, fmt.Errorf("usage log: an entry of another user than %s", user)
		}
		if entry.Buckets == nil {
			return nil, fmt.Errorf("usage log: the entry of %s has no bucket list", user)
		}
		for _, record := range *entry.Buckets {
			if record.Bucket == nil || record.Categories == nil {
				return nil, fmt.Errorf("usage log: a record of %s has no bucket name or no category list", user)
			}
			if *record.Bucket != bucket {
				continue
			}
			seen := map[string]bool{}
			for _, c := range *record.Categories {
				if c.Category == nil || *c.Category == "" {
					return nil, fmt.Errorf("usage log: a category of %s has no name", bucket)
				}
				if c.Sent == nil || c.Received == nil || c.Ops == nil || c.Successful == nil {
					return nil, fmt.Errorf("usage log: the category %s of %s lacks a counter", *c.Category, bucket)
				}
				if seen[*c.Category] {
					return nil, fmt.Errorf("usage log: the category %s is listed twice in one record of %s", *c.Category, bucket)
				}
				seen[*c.Category] = true
				sum := usage[*c.Category]
				sum.Sent += *c.Sent
				sum.Received += *c.Received
				sum.Ops += *c.Ops
				sum.Successful += *c.Successful
				usage[*c.Category] = sum
			}
		}
	}
	return usage, nil
}

// usageGrew requires that no counter of before is smaller or gone in after.
// The usage log only adds, so a total that went down means the log was
// trimmed or read from somewhere else between the two samples, and they say
// nothing about the uploads.
func usageGrew(before, after bucketUsage) error {
	categories := make([]string, 0, len(before))
	for name := range before {
		categories = append(categories, name)
	}
	slices.Sort(categories)
	for _, name := range categories {
		was, now := before[name], after[name]
		if _, ok := after[name]; !ok {
			return fmt.Errorf("usage not observed: the category %s is gone from the usage log", name)
		}
		if now.Sent < was.Sent || now.Received < was.Received || now.Ops < was.Ops || now.Successful < was.Successful {
			return fmt.Errorf("usage not observed: the category %s went down from %+v to %+v", name, was, now)
		}
	}
	return nil
}

// checkCreationLogged requires the usage log of a bucket before the uploads: the
// creation of the bucket is in it, so usage logging is enabled and its flush
// reaches the log, and no upload is.
func checkCreationLogged(usage bucketUsage) error {
	created, ok := usage[categoryCreateBucket]
	if !ok || created.Ops != 1 || created.Successful != 1 {
		return fmt.Errorf("condition not established: the usage log does not hold the one successful creation of the bucket: %v", usage)
	}
	for _, name := range []string{categoryPut, categoryPost} {
		if _, ok := usage[name]; ok {
			return fmt.Errorf("condition not established: the usage log holds %s before any upload: %v", name, usage)
		}
	}
	return nil
}

// uploaded returns the counters of the one upload of a bucket: category
// must be in the usage log, and the other upload category must not be.
func uploaded(usage bucketUsage, category string) (*usageCounters, error) {
	other := categoryPost
	if category == categoryPost {
		other = categoryPut
	}
	if _, ok := usage[other]; ok {
		return nil, fmt.Errorf("usage not observed: the bucket of the %s upload holds a %s: %v", category, other, usage)
	}
	counters, ok := usage[category]
	if !ok {
		return nil, nil
	}
	return &counters, nil
}

// usage reads the usage log of the uploader's bucket and compares it with the reading before.
func (u *uploader) usage(ctx context.Context, lab *harness.Lab) (bucketUsage, error) {
	report, err := lab.Gateway.Admin(ctx, "usage", "show", "--uid", u.user, "--show-log-entries=true", "--show-log-sum=false")
	if err != nil {
		return nil, err
	}
	got, err := parseUsage(report, u.user, u.bucket)
	if err != nil {
		return nil, err
	}
	if err := usageGrew(u.last, got); err != nil {
		return nil, err
	}
	u.last = got
	return got, nil
}

// waitCreationLogged waits until the usage log has the creation of the bucket, and requires
// that it has no upload yet.
func waitCreationLogged(lab *harness.Lab, u *uploader) {
	lab.T.Helper()
	seen, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (bucketUsage, bool, error) {
		got, err := u.usage(ctx, lab)
		_, created := got[categoryCreateBucket]
		return got, created, err
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the usage log does not have the creation of %s, so usage logging is not enabled or not flushed: %v", u.bucket, err)
	}
	if err := checkCreationLogged(seen.Value); err != nil {
		lab.T.Fatalf("bucket %s: %v", u.bucket, err)
	}
}

// waitUploadLogged waits until the usage log has the upload as an operation of the category
// and returns its counters.
func waitUploadLogged(lab *harness.Lab, u *uploader, category string) usageCounters {
	lab.T.Helper()
	seen, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (*usageCounters, bool, error) {
		got, err := u.usage(ctx, lab)
		if err != nil {
			return nil, false, err
		}
		found, err := uploaded(got, category)
		return found, found != nil, err
	})
	if err != nil {
		lab.T.Fatalf("usage not observed: the usage log of %s does not have a %s: %v", u.bucket, category, err)
	}
	lab.T.Logf("%s: %+v", category, *seen.Value)
	return *seen.Value
}

func requireOneSuccess(t *testing.T, c usageCounters) {
	t.Helper()
	if c.Ops != 1 || c.Successful != 1 {
		t.Fatalf("condition not established: the usage log has %d operations, %d successful, want one successful operation", c.Ops, c.Successful)
	}
}

func requireReceived(t *testing.T, c usageCounters, want uint64) {
	t.Helper()
	if c.Received != want {
		t.Fatalf("control not established: the usage log has %d received bytes for the upload of %d bytes", c.Received, want)
	}
}
