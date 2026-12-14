package page

import (
	"net/url"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		query string
		want  Params
	}{
		{"", Params{Page: 1, Size: 20}},
		{"page=3&page_size=50", Params{Page: 3, Size: 50}},
		{"page=0&page_size=0", Params{Page: 1, Size: 20}},
		{"page=-4&page_size=-1", Params{Page: 1, Size: 20}},
		{"page=abc&page_size=xyz", Params{Page: 1, Size: 20}},
		{"page_size=100000", Params{Page: 1, Size: MaxSize}},
	}
	for _, c := range cases {
		values, _ := url.ParseQuery(c.query)
		if got := Parse(values); got != c.want {
			t.Errorf("Parse(%q) = %+v, want %+v", c.query, got, c.want)
		}
	}
}

func TestOffset(t *testing.T) {
	if got := (Params{Page: 3, Size: 20}).Offset(); got != 40 {
		t.Fatalf("offset = %d, want 40", got)
	}
}
