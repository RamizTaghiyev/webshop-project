package api

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

const (
	defaultLimit = 20
	maxLimit     = 50
	maxQueryLen  = 200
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
		Page:     1,
		Limit:    defaultLimit,
	}
	if len(p.Q) > maxQueryLen {
		return p, fmt.Errorf("q must be at most %d characters", maxQueryLen)
	}
	if p.Sort == "" {
		p.Sort = "newest"
	}
	if !validSorts[p.Sort] {
		return p, errors.New("sort must be one of newest, price_asc, price_desc")
	}
	var err error
	if p.Page, err = positiveInt(v, "page", 1); err != nil {
		return p, err
	}
	if p.Limit, err = positiveInt(v, "limit", defaultLimit); err != nil {
		return p, err
	}
	p.Limit = min(p.Limit, maxLimit)
	// Keep the offset well inside int32 (the type sqlc generates for OFFSET).
	if p.Page > 100_000 {
		return p, errors.New("page is too large")
	}
	return p, nil
}

func positiveInt(v url.Values, key string, fallback int) (int, error) {
	s := v.Get(key)
	if s == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%s must be a positive integer", key)
	}
	return n, nil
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
