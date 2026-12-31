package unknown_retention_period_prunes_all

import "testing"

func TestNewAnswer(t *testing.T) {
	for name, c := range map[string]struct {
		code   int
		output string
		want   answer
	}{
		"the period is refused":   {2, "Error ENOENT: Retention spec 2T is invalid", refused},
		"there is no schedule":    {2, "Error ENOENT: No schedule found for /unknown", failed},
		"the database is locked":  {5, "Error EIO: database is locked", failed},
		"another spec is refused": {2, "Error ENOENT: Retention spec 10n is invalid", failed},
		"the period is accepted":  {0, "Retention added to path /unknown", accepted},
	} {
		if got := newAnswer("2T", c.code, c.output); got != c.want {
			t.Errorf("%s: got %s, want %s", name, got, c.want)
		}
	}
}
