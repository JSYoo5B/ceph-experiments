package rgw_compressed_copy_accounting_test

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

func TestClassifyCopyResult(t *testing.T) {
	const ns = `xmlns="http://s3.amazonaws.com/doc/2006-03-01/"`
	for _, tc := range []struct {
		body string
		want harness.RGWResultBody
	}{
		{`<?xml version="1.0" encoding="UTF-8"?><CopyObjectResult ` + ns + `><ETag>"e"</ETag></CopyObjectResult>`, harness.RGWResultBody{}},
		{`<CopyObjectResult><ETag>"e"</ETag></CopyObjectResult>`, harness.RGWResultBody{}},
		{`<Error><Code>InternalError</Code><Message>plain</Message></Error>`, harness.RGWResultBody{Error: true, Code: "InternalError", Message: "plain"}},
		{`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<Error ` + ns + `><Code>SlowDown</Code><Message>namespaced</Message></Error>`, harness.RGWResultBody{Error: true, Code: "SlowDown", Message: "namespaced"}},
	} {
		got, err := harness.RGWClassifyResultBody([]byte(tc.body), "CopyObjectResult")
		if err != nil || got != tc.want {
			t.Errorf("RGWClassifyResultBody(%q) = %+v, %v; want %+v", tc.body, got, err, tc.want)
		}
	}
	for _, body := range []string{"", "<", `<CompleteMultipartUploadResult/>`, `<CopyObjectResult/><Error/>`, `<CopyObjectResult>`} {
		if got, err := harness.RGWClassifyResultBody([]byte(body), "CopyObjectResult"); err == nil {
			t.Errorf("RGWClassifyResultBody(%q) = %+v, want an error", body, got)
		}
	}
}

func TestJudgeCopy(t *testing.T) {
	data := []byte("test")
	cold := ccObservation{Data: data, Index: ccIndexEntry{Size: 4, AccountedSize: 4, StorageClass: ccColdClass}, Stats: ccStats{Size: 4, SizeUtilized: 4, NumObjects: 1}, ListedSize: 4}
	z := cold
	z.Index.StorageClass = "STANDARD"
	z.Compression = &ccCompression{Type: "zlib", OrigSize: 4, Blocks: []ccBlock{{Len: 2}}}
	z.Index.Size, z.Stats.SizeUtilized = 2, 2
	wrong := cold
	wrong.Index.AccountedSize, wrong.Stats.Size, wrong.ListedSize = 2, 2, 2
	for _, dst := range []ccObservation{cold, wrong} {
		got, err := judgeCopy(data, z, cold, z, cold, dst)
		if err != nil || (len(got) > 0) != (dst.ListedSize == 2) {
			t.Errorf("%s: %v %v", dst, got, err)
		}
	}
	for name, alter := range map[string]func(*ccObservation){
		"corruption": func(o *ccObservation) { o.Data = []byte("xxxx") },
		"compressed": func(o *ccObservation) { *o = z },
		"listing":    func(o *ccObservation) { o.ListedSize = 4 },
		"stats":      func(o *ccObservation) { o.Stats.Size = 4 },
		"index":      func(o *ccObservation) { o.Index.AccountedSize = 4 },
		"other":      func(o *ccObservation) { o.Index.AccountedSize, o.Stats.Size, o.ListedSize = 1, 1, 1 },
	} {
		dst := wrong
		alter(&dst)
		if _, err := judgeCopy(data, z, cold, z, cold, dst); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	if _, err := judgeCopy(data, z, cold, z, wrong, wrong); err == nil {
		t.Error("accepted broken plain control")
	}
}
