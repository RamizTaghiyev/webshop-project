package delivery

import (
	"net/http/httptest"
	"testing"
)

func TestCounts(t *testing.T) {
	for rng, want := range map[string]bool{
		"":              true,
		"bytes=0-":      true,
		"bytes=0-1023":  true,
		"bytes=1024-":   false,
		"bytes=500-999": false,
	} {
		r := httptest.NewRequest("GET", "/", nil)
		if rng != "" {
			r.Header.Set("Range", rng)
		}
		if got := counts(r); got != want {
			t.Errorf("Range %q: counts = %v, want %v", rng, got, want)
		}
	}
	if counts(httptest.NewRequest("HEAD", "/", nil)) {
		t.Error("HEAD counted as a download")
	}
}
