package catalog

import (
	"net/url"
	"strings"
	"testing"
)

func TestParseListParams(t *testing.T) {
	tests := []struct {
		query   string
		want    listParams
		wantErr string
	}{
		{query: "", want: listParams{Sort: "newest", Page: 1, Limit: 20}},
		{query: "q=+tree+&type=audio&category=c&tag=t&sort=price_asc&page=3&limit=10",
			want: listParams{Q: "tree", Type: "audio", Category: "c", Tag: "t", Sort: "price_asc", Page: 3, Limit: 10}},
		{query: "limit=500", want: listParams{Sort: "newest", Page: 1, Limit: 50}},
		{query: "sort=price_desc", want: listParams{Sort: "price_desc", Page: 1, Limit: 20}},
		{query: "sort=cheapest", wantErr: "sort must be"},
		{query: "page=0", wantErr: "page must be a positive integer"},
		{query: "page=-1", wantErr: "page must be a positive integer"},
		{query: "page=abc", wantErr: "page must be a positive integer"},
		{query: "limit=0", wantErr: "limit must be a positive integer"},
		{query: "limit=1.5", wantErr: "limit must be a positive integer"},
		{query: "page=100001", wantErr: "page is too large"},
		{query: "q=" + strings.Repeat("x", 201), wantErr: "q must be at most 200"},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			v, err := url.ParseQuery(tt.query)
			if err != nil {
				t.Fatal(err)
			}
			got, err := parseListParams(v)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestListParamsOffset(t *testing.T) {
	if got := (listParams{Page: 3, Limit: 20}).offset(); got != 40 {
		t.Fatalf("offset = %d, want 40", got)
	}
}

func TestBooleanSearch(t *testing.T) {
	tests := map[string]string{
		"":                         "",
		"tree":                     "+tree*",
		"Low-poly  Tree":           "+low* +poly* +tree*",
		`+forest -tree* "x" (a)~<`: "+forest* +tree*",  // operators stripped, short words dropped
		"the trees of the forest":  "+trees* +forest*", // stopwords dropped
		"a 3d":                     "",
		"Überwald":                 "+überwald*",
	}
	for in, want := range tests {
		if got := booleanSearch(in); got != want {
			t.Errorf("booleanSearch(%q) = %q, want %q", in, got, want)
		}
	}
}
