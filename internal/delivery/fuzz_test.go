package delivery

import (
	"net/http"
	"testing"
)

func FuzzEncodingExclusions(f *testing.F) {
	for _, s := range []string{"", "gzip", "br;q=0.5", "*;q=0", "identity;q=1", "gzip;q=0,gzip", "br;q=1.001"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 32768 {
			return
		}
		h := make(http.Header)
		h.Add("Accept-Encoding", s)
		h.Add("Accept-Encoding", "gzip;q=0,br;q=0,identity;q=0")
		if _, ok := SelectEncoding(h, []Encoding{Brotli, Gzip, Identity}); ok {
			t.Fatal("explicit exclusion ignored")
		}
	})
}
