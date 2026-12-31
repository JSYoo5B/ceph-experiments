package empty_sse_header

import "testing"

func TestIsPlainPut(t *testing.T) {
	seed := content{Exists: true, Data: "old", VersionID: "v1", Versions: []version{{"v1", true}}}
	both := []version{{"v2", true}, {"v1", false}}
	for name, c := range map[string]struct {
		before, after content
		versionID     string
		want          bool
	}{
		"a new key":                      {content{}, content{Exists: true, Data: "new", Versions: []version{{"null", true}}}, "", true},
		"a new version":                  {seed, content{Exists: true, Data: "new", VersionID: "v2", Versions: both}, "v2", true},
		"nothing is stored":              {content{}, content{}, "", false},
		"the old version is still there": {seed, seed, "v2", false},
		"other data":                     {content{}, content{Exists: true, Data: "other", Versions: []version{{"null", true}}}, "", false},
		"encrypted":                      {content{}, content{Exists: true, Data: "new", Encryption: "AES256", Versions: []version{{"null", true}}}, "", false},
		"the old version is gone":        {seed, content{Exists: true, Data: "new", VersionID: "v2", Versions: both[:1]}, "v2", false},
		"the answer has another version": {seed, content{Exists: true, Data: "new", VersionID: "v2", Versions: both}, "v3", false},
		"the answer has no version":      {seed, content{Exists: true, Data: "new", Versions: []version{{"null", true}, {"v1", true}}}, "", false},
	} {
		if got := c.after.isPlainPut(c.before, "new", c.versionID); got != c.want {
			t.Errorf("%s: got %t, want %t", name, got, c.want)
		}
	}
}
