package dangling_symlink_create

import "testing"

func TestOutcomeOf(t *testing.T) {
	file, source := entry{Type: "file", Inode: 1}, entry{Type: "file", Inode: 2}
	link := entry{Type: "symlink", Inode: 3, Target: "there/absent"}
	newDirectory, newLink := entry{Type: "directory", Inode: 4}, entry{Type: "symlink", Inode: 5, Target: symlinkText}
	absent := []string{"absent"}
	for name, c := range map[string]struct {
		operation string
		before    entry
		err       string
		after     directory
		want      outcome
	}{
		"mkdir at a free name":              {"mkdir", entry{}, "", directory{Name: newDirectory}, created},
		"link at a free name":               {"link", entry{}, "", directory{Name: source}, created},
		"symlink at a free name":            {"symlink", entry{}, "", directory{Name: newLink}, created},
		"a file instead of a hard link":     {"link", entry{}, "", directory{Name: file}, other},
		"a symlink with another text":       {"symlink", entry{}, "", directory{Name: link}, other},
		"a free name is refused":            {"mkdir", entry{}, "EACCES", directory{}, other},
		"EEXIST at a file":                  {"mknod", file, "EEXIST", directory{Name: file}, refused},
		"EEXIST at a dangling symlink":      {"mkdir", link, "EEXIST", directory{Name: link}, refused},
		"EEXIST, but the file is another":   {"mknod", file, "EEXIST", directory{Name: source}, other},
		"EEXIST, but the target exists":     {"mkdir", link, "EEXIST", directory{Name: link, Absent: newDirectory, There: absent}, other},
		"another error":                     {"mkdir", link, "ENOENT", directory{Name: link}, other},
		"mkdir through a symlink":           {"mkdir", link, "", directory{Name: link, Absent: newDirectory, There: absent}, followed},
		"link through a symlink":            {"link", link, "", directory{Name: link, Absent: source, There: absent}, followed},
		"symlink through a symlink":         {"symlink", link, "", directory{Name: link, Absent: newLink, There: absent}, followed},
		"another entry at the target":       {"mkdir", link, "", directory{Name: link, Absent: file, There: absent}, other},
		"a file there that is no hard link": {"link", link, "", directory{Name: link, Absent: file, There: absent}, other},
		"another name beside the target":    {"mkdir", link, "", directory{Name: link, Absent: newDirectory, There: []string{"absent", "x"}}, other},
		"success without an entry":          {"mkdir", link, "", directory{Name: link}, other},
		"the symlink is replaced":           {"symlink", link, "", directory{Name: newLink}, other},
	} {
		c.after.Source, c.after.Kept = source, file
		if got := outcomeOf(c.operation, attempt{NameBefore: c.before, Error: c.err}, c.after); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
		c.after.Kept = entry{}
		if got := outcomeOf(c.operation, attempt{NameBefore: c.before, Error: c.err}, c.after); got != other {
			t.Errorf("%s without the file kept: %s", name, got)
		}
	}
}
