package content

import (
	_ "embed"
	"fmt"
	"github.com/NullifiedSec/potato/internal/strictjson"
	"reflect"
	"strings"
	"time"

	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

//go:embed locales.json
var localeJSON []byte

type Labels struct {
	SkipContent, Task                                                                 string
	HomeTitle, HomeDescription                                                        string
	Name, Direction, Home, Blog, Search, Query, Empty                                 string
	Main, Languages, Status, Presentation, Terminal, Lightweight, Enhanced, Automatic string
	Privacy, Standard, Private, Strict, Published                                     string
	Results                                                                           map[string]string
	Months                                                                            []string
}

var codes = []string{"en", "bn", "ar"}

func validateCatalog(raw []byte) (map[string]Labels, error) {
	var m map[string]Labels
	if err := strictjson.Decode(raw, &m); err != nil {
		return nil, err
	}
	if len(m) != len(codes) {
		return nil, fmt.Errorf("unexpected locale catalog count")
	}
	for _, code := range codes {
		l, ok := m[code]
		if !ok || (l.Direction != "ltr" && l.Direction != "rtl") || len(l.Months) != 12 || l.Results["other"] == "" {
			return nil, fmt.Errorf("invalid locale catalog: %s", code)
		}
		value := reflect.ValueOf(l)
		for i := 0; i < value.NumField(); i++ {
			f := value.Field(i)
			if f.Kind() == reflect.String && strings.TrimSpace(f.String()) == "" {
				return nil, fmt.Errorf("locale %s missing %s", code, value.Type().Field(i).Name)
			}
		}
		for _, month := range l.Months {
			if strings.TrimSpace(month) == "" {
				return nil, fmt.Errorf("locale %s empty month", code)
			}
		}
		for key, pattern := range l.Results {
			switch key {
			case "zero", "one", "two", "few", "many", "other":
			default:
				return nil, fmt.Errorf("locale %s unknown plural category", code)
			}
			if strings.TrimSpace(pattern) == "" || strings.Count(pattern, "%s") > 1 {
				return nil, fmt.Errorf("locale %s invalid plural pattern", code)
			}
		}
	}
	return m, nil
}

var labels = func() map[string]Labels {
	m, err := validateCatalog(localeJSON)
	if err != nil {
		panic(err)
	}
	return m
}()
var tags = func() []language.Tag {
	out := make([]language.Tag, len(codes))
	for i, c := range codes {
		out[i] = language.MustParse(c)
	}
	return out
}()
var matcher = language.NewMatcher(tags)
var printers = func() map[string]*message.Printer {
	m := make(map[string]*message.Printer)
	for i, c := range codes {
		m[c] = message.NewPrinter(tags[i])
	}
	return m
}()

func Locale(code string) (Labels, bool) { v, ok := labels[code]; return v, ok }
func LabelsFor(code string) Labels {
	if l, ok := Locale(code); ok {
		return l
	}
	return labels["en"]
}
func Locales() []string            { return append([]string(nil), codes...) }
func Direction(code string) string { return LabelsFor(code).Direction }

// MatchLocale only accepts confident matches; unsupported or malformed input
// falls back to English. The canonical URL codes are the configured catalog IDs.
func MatchLocale(header string) string {
	if len(header) > 1024 {
		return "en"
	}
	ts, _, err := language.ParseAcceptLanguage(header)
	if err != nil || len(ts) == 0 {
		return "en"
	}
	for _, t := range ts {
		_, i, confidence := matcher.Match(t)
		if confidence >= language.High {
			return codes[i]
		}
	}
	return "en"
}

func Number(code string, n int) string {
	p := printers[code]
	if p == nil {
		p = printers["en"]
	}
	return p.Sprintf("%d", n)
}
func ResultCount(code string, n int) string {
	l := LabelsFor(code)
	f := plural.Cardinal.MatchPlural(language.Make(code), n, 0, 0, 0, 0)
	key := "other"
	switch f {
	case plural.Zero:
		key = "zero"
	case plural.One:
		key = "one"
	case plural.Two:
		key = "two"
	case plural.Few:
		key = "few"
	case plural.Many:
		key = "many"
	}
	pattern := l.Results[key]
	if pattern == "" {
		pattern = l.Results["other"]
	}
	return strings.ReplaceAll(pattern, "%s", Number(code, n))
}

// Date renders a Gregorian UTC date, without inventing a visitor timezone.
func Date(code string, t time.Time) string {
	t = t.UTC()
	l := LabelsFor(code)
	day, year := Number(code, t.Day()), Number(code, t.Year())
	// Year has no grouping separators.
	year = fmt.Sprintf("%04d", t.Year())
	if code == "bn" || code == "ar" {
		var b strings.Builder
		for _, r := range year {
			if code == "bn" {
				b.WriteRune('০' + r - '0')
			} else {
				b.WriteRune('٠' + r - '0')
			}
		}
		year = b.String()
	}
	if code == "en" {
		return l.Months[t.Month()-1] + " " + day + ", " + year
	}
	return day + " " + l.Months[t.Month()-1] + " " + year
}
