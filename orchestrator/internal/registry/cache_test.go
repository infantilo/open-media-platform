package registry

import "testing"

// Bytegleiche Antworten werden nicht erneut ausgewertet, geänderte schon.
func TestClientDecodeCache(t *testing.T) {
	c := NewClient("http://x", nil)
	get := func(body string) []is04Flow {
		var out []is04Flow
		if err := c.decode("flows", []byte(body), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	a := get(`[{"id":"1"}]`)
	if b := get(`[{"id":"1"}]`); &a[0] != &b[0] {
		t.Fatal("gleiche Antwort neu ausgewertet")
	}
	if n := get(`[{"id":"2"}]`); n[0].ID != "2" || a[0].ID != "1" {
		t.Fatalf("Änderung nicht übernommen: %+v %+v", n, a)
	}
}
