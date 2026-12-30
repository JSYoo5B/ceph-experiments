package head_write_timeout_deletes_tails_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		late             object
		symptom, failure bool
	}{
		"the data is gone":       {object{200, 404, "NoSuchKey", false}, true, false},
		"the object is whole":    {whole, false, false},
		"the read has a timeout": {object{200, 408, "RequestTimeout", false}, false, true},
		"the read fails":         {object{200, 500, "InternalError", false}, false, true},
		"the gateway is busy":    {object{200, 503, "SlowDown", false}, false, true},
		"another code":           {object{200, 404, "NoSuchBucket", false}, false, true},
		"HEAD does not find it":  {object{404, 404, "NoSuchKey", false}, false, true},
		"it has other data":      {object{200, 200, "", false}, false, true},
	} {
		symptoms, err := judge(c.late)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
