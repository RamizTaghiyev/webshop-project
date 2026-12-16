package catalog

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/httpx"
)

var validSorts = map[string]bool{"newest": true, "price_asc": true, "price_desc": true}

// listParams are the validated query parameters of GET /api/products.
type listParams struct {
	Q        string
	Type     string
	Category string
	Tag      string
	Sort     string
	Page     int
	Limit    int
}

func (p listParams) offset() int { return (p.Page - 1) * p.Limit }

func parseListParams(v url.Values) (listParams, error) {
	p := listParams{
		Q:        strings.TrimSpace(v.Get("q")),
		Type:     strings.TrimSpace(v.Get("type")),
		Category: strings.TrimSpace(v.Get("category")),
		Tag:      strings.TrimSpace(v.Get("tag")),
		Sort:     v.Get("sort"),
	}
	if len(p.Q) > httpx.MaxQueryLen {
		return p, fmt.Errorf("q must be at most %d characters", httpx.MaxQueryLen)
	}
	if p.Sort == "" {
		p.Sort = "newest"
	}
	if !validSorts[p.Sort] {
		return p, errors.New("sort must be one of newest, price_asc, price_desc")
	}
	page, err := httpx.ParsePage(v)
	if err != nil {
		return p, err
	}
	p.Page, p.Limit = page.Page, page.Limit
	return p, nil
}

// InnoDB full-text defaults: words shorter than innodb_ft_min_token_size (3) and the
// built-in stopwords are not indexed. Requiring one of them ("+the*") would match
// nothing, so they are dropped from the search instead.
const minTokenLen = 3

var stopwords = map[string]bool{
	"about": true, "an": true, "are": true, "as": true, "at": true, "be": true, "by": true,
	"com": true, "de": true, "en": true, "for": true, "from": true, "how": true, "in": true,
	"is": true, "it": true, "la": true, "of": true, "on": true, "or": true, "that": true,
	"the": true, "this": true, "to": true, "was": true, "what": true, "when": true,
	"where": true, "who": true, "will": true, "with": true, "und": true, "www": true,
}

// booleanSearch turns free text into a MySQL BOOLEAN MODE expression where every
// word must match as a prefix: "low poly" -> "+low* +poly*". Operator characters
// are dropped, so user input can't change the meaning of the query. Returns ""
// when nothing searchable is left.
func booleanSearch(q string) string {
	words := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	terms := make([]string, 0, len(words))
	for _, w := range words {
		if len([]rune(w)) < minTokenLen || stopwords[w] {
			continue
		}
		terms = append(terms, "+"+w+"*")
	}
	return strings.Join(terms, " ")
}
