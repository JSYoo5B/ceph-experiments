package ssec_multipart_completion

import (
	"net/http"
	"testing"
)

func TestParseCompletion(t *testing.T) {
	const (
		namespace = `xmlns="http://s3.amazonaws.com/doc/2006-03-01/"`
		missing   = "<Code>InvalidArgument</Code><Message>Requests specifying Server Side Encryption with Customer provided keys must provide a valid encryption algorithm.</Message></Error>"
	)
	for name, c := range map[string]struct {
		status  int
		body    string
		want    completion
		wantErr bool
	}{
		"completed": {http.StatusOK, `<?xml version="1.0" encoding="UTF-8"?><CompleteMultipartUploadResult ` + namespace + `><Key>k</Key><ETag>"e-1"</ETag><ChecksumSHA256>c-1</ChecksumSHA256></CompleteMultipartUploadResult>`,
			completion{Status: http.StatusOK, Completed: true, SHA256: "c-1"}, false},
		"an error after the status 200": {http.StatusOK, "<Error>" + missing,
			completion{Status: http.StatusOK, Code: algorithmMissing.Code, Message: algorithmMissing.Message}, false},
		"refused":                       {http.StatusBadRequest, "<Error>" + missing, algorithmMissing, false},
		"refused with a namespace":      {http.StatusBadRequest, "<Error " + namespace + ">" + missing, algorithmMissing, false},
		"refused without a body":        {http.StatusForbidden, "", completion{Status: http.StatusForbidden}, false},
		"a server failure without XML":  {http.StatusInternalServerError, "unavailable", completion{Status: http.StatusInternalServerError}, false},
		"an empty body":                 {http.StatusOK, "", completion{Status: http.StatusOK}, true},
		"no XML":                        {http.StatusOK, "not xml", completion{Status: http.StatusOK}, true},
		"a result without an ETag":      {http.StatusOK, "<CompleteMultipartUploadResult><Key>k</Key></CompleteMultipartUploadResult>", completion{Status: http.StatusOK}, true},
		"the result of another request": {http.StatusOK, `<CopyObjectResult><ETag>"e"</ETag></CopyObjectResult>`, completion{Status: http.StatusOK}, true},
		"an incomplete document":        {http.StatusOK, `<CompleteMultipartUploadResult><ETag>"e"</ETag>`, completion{Status: http.StatusOK}, true},
	} {
		got, err := parseCompletion(c.status, []byte(c.body))
		if got != c.want || (err != nil) != c.wantErr {
			t.Errorf("%s: %+v, %v, want %+v", name, got, err, c.want)
		}
	}
}

func TestCompositeSHA256(t *testing.T) {
	// The part has the SHA-256 of no bytes, and the object has the SHA-256 of these 32 bytes.
	if got, want := compositeSHA256(t, "47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU="), "Xfbg4nYTWdMKgnUFjimfzAOBU0VF9Vz0PkGYP11MlFY=-1"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}
