package user_modify_drops_user_policy

import (
	"encoding/xml"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

// answer is the status of a request and the error code, if it has one.
type answer struct {
	Status int
	Code   string
}

var (
	created = answer{Status: http.StatusOK}
	denied  = answer{Status: http.StatusForbidden, Code: "AccessDenied"}
)

// createUser creates a user and returns a client for it.
func createUser(lab *harness.Lab, id string) harness.S3Client {
	lab.T.Helper()
	user, err := lab.Gateway.CreateUser(lab.Ctx, rgw.UserConfig{ID: id, DisplayName: "user with a policy"})
	if err != nil {
		lab.T.Fatal(err)
	}
	client := lab.S3
	client.AccessKey, client.SecretKey, err = user.CreationKey().Credentials()
	if err != nil {
		lab.T.Fatal(err)
	}
	return client
}

// createBucket sends CreateBucket. The buckets go with the cluster.
func createBucket(lab *harness.Lab, client harness.S3Client, name string) answer {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodPut, "/"+name, nil, nil)
	a := answer{r.Code, harness.S3ErrorCode(r.Body)}
	lab.T.Logf("creation of %s: %+v", name, a)
	return a
}

// allowPolicyRequests lets the user of the lab manage the policies of other users.
func allowPolicyRequests(lab *harness.Lab) {
	lab.T.Helper()
	harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "caps", "add", "--access-key", lab.S3.AccessKey, "--caps", "user-policy=*")
}

// iam sends an IAM request of the user of the lab.
func iam(lab *harness.Lab, parameters url.Values) harness.S3Response {
	lab.T.Helper()
	return harness.S3Do(lab.T, lab.Ctx, lab.S3, "iam", http.MethodPost, "/", []byte(parameters.Encode()),
		http.Header{"Content-Type": {"application/x-www-form-urlencoded"}})
}

func putUserPolicy(lab *harness.Lab, user, name, policy string) {
	lab.T.Helper()
	harness.S3Require(lab.T, iam(lab, url.Values{
		"Action": {"PutUserPolicy"}, "UserName": {user}, "PolicyName": {name}, "PolicyDocument": {policy},
	}), http.StatusOK)
}

// policyList is the answer to ListUserPolicies.
type policyList struct {
	Answer answer
	Names  []string
}

// none tells whether the user has no policy. It then gets an empty list or NoSuchEntity.
func (l policyList) none() bool {
	return len(l.Names) == 0 && (l.Answer.Status == http.StatusOK || l.Answer == answer{http.StatusNotFound, "NoSuchEntity"})
}

func (l policyList) only(name string) bool {
	return l.Answer.Status == http.StatusOK && slices.Equal(l.Names, []string{name})
}

func listUserPolicies(lab *harness.Lab, user string) policyList {
	lab.T.Helper()
	r := iam(lab, url.Values{"Action": {"ListUserPolicies"}, "UserName": {user}})
	l := policyList{Answer: answer{r.Code, harness.S3ErrorCode(r.Body)}}
	if r.Code == http.StatusOK {
		var list struct {
			Names []string `xml:"ListUserPoliciesResult>PolicyNames>member"`
		}
		if err := xml.Unmarshal(r.Body, &list); err != nil {
			lab.T.Fatal(err)
		}
		l.Names = list.Names
	}
	lab.T.Logf("the policies of %s: %+v", user, l)
	return l
}

func requireCreated(t *testing.T, a answer) {
	t.Helper()
	if a != created {
		t.Fatalf("control not established: a bucket without a policy: %+v", a)
	}
}

func requireListed(t *testing.T, l policyList, name string) {
	t.Helper()
	if !l.only(name) {
		t.Fatalf("control not established: the policies before the change of the user: %+v", l)
	}
}

func requireDenied(t *testing.T, a answer) {
	t.Helper()
	if a != denied {
		t.Fatalf("control not established: a bucket against the policy: %+v", a)
	}
}
