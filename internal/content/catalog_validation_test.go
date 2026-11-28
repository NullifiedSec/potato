package content

import (
	"encoding/json"
	"testing"
)

func TestCatalogValidation(t *testing.T) {
	if _, err := validateCatalog(localeJSON); err != nil {
		t.Fatal(err)
	}
	for _, alter := range []func(map[string]Labels){
		func(m map[string]Labels) { l := m["bn"]; l.Search = ""; m["bn"] = l },
		func(m map[string]Labels) { l := m["ar"]; l.Months[0] = ""; m["ar"] = l },
		func(m map[string]Labels) { l := m["en"]; l.Results["unknown"] = "bad"; m["en"] = l },
		func(m map[string]Labels) { delete(m, "en") },
	} {
		var m map[string]Labels
		if err := json.Unmarshal(localeJSON, &m); err != nil {
			t.Fatal(err)
		}
		alter(m)
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = validateCatalog(raw); err == nil {
			t.Fatal("invalid catalog accepted")
		}
	}
}
