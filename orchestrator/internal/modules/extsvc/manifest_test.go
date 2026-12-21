package extsvc

import "testing"

func TestMatchPathTailWildcard(t *testing.T) {
	cases := []struct {
		pat, path string
		want      bool
	}{
		{"/files/{id}/{p...}", "/files/a/b", true},
		{"/files/{id}/{p...}", "/files/a/b/c/d.js", true},
		{"/files/{id}/{p...}", "/files/a", false},
		{"/files/{id}/{p...}", "/files/a//b", false},
		{"/files/{id}/{p...}", "/files/a/../b", false},
		{"/x/{p...}", "/y/a", false},
		{"/a/{id}", "/a/b/c", false},
	}
	for _, c := range cases {
		if got := matchPath(c.pat, c.path); got != c.want {
			t.Errorf("matchPath(%q, %q) = %v, want %v", c.pat, c.path, got, c.want)
		}
	}
}
