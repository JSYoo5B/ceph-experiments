package s3select_json_where_crash

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestSelectJSON runs an SQL query on a JSON document whose FROM clause lacks the array.
func TestSelectJSON(t *testing.T) {
	// Given an object with a JSON document. A query with S3Object[*] returns its data.
	const document = `{"employee": {"name": "raju", "salary": 56000}}`
	lab := harness.Start(t)
	store(lab, document)
	requireData(t, query(lab, "select * from S3Object[*];"), "raju")

	// When the FROM clause of a query is S3Object alone.
	answer := query(lab, "select * from S3Object where employee.name=raju;")
	gateway := readGateway(lab, answer.Lost)
	object := get(lab)

	// Then the query gets an answer, with an error or not, and the gateway still returns the
	// object. The defect is reproduced if the gateway crashes while it reads the clause.
	switch {
	case answer.Lost && gateway.crashedInFromClause() && object.Lost:
		lab.Reproduced("the gateway crashed while it read the FROM clause, and the query got no complete answer")
	case answer.answered() && gateway.works() && object.is(document):
		lab.NotReproduced()
	default:
		t.Fatalf("the gateway failed in another way: the query %+v, %+v, the object %+v", answer, gateway, object)
	}
}
