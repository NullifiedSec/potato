package strictjson

import "testing"

func TestDecode(t *testing.T) {
	for _, s := range []string{`{"status":"draft","STATUS":"published"}`, `{"status":"draft","status":"published"}`, `{"child":{"x":1,"x":2}}`, `{"status":"draft"} {}`, `{"status":"draft","unknown":true}`} {
		var v struct {
			Status string
			Child  map[string]int
		}
		if Decode([]byte(s), &v) == nil {
			t.Fatalf("accepted %s", s)
		}
	}
	var v struct{ Status string }
	if err := Decode([]byte(`{"status":"draft"}`), &v); err != nil || v.Status != "draft" {
		t.Fatal(v, err)
	}
}
