package httpx

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
)

const (
	DefaultLimit = 20
	MaxLimit     = 50
	// MaxQueryLen caps free-text search parameters.
	MaxQueryLen = 200
	// maxPage keeps the offset well inside int32 (the type sqlc generates for OFFSET).
	maxPage = 100_000
)

// Page is a validated page/limit pair from the query string.
type Page struct {
	Page  int
	Limit int
}

func (p Page) Offset() int { return (p.Page - 1) * p.Limit }

// ParsePage reads "page" (default 1) and "limit" (default DefaultLimit, capped at MaxLimit).
func ParsePage(v url.Values) (Page, error) {
	p := Page{Page: 1, Limit: DefaultLimit}
	var err error
	if p.Page, err = positiveInt(v, "page", 1); err != nil {
		return p, err
	}
	if p.Limit, err = positiveInt(v, "limit", DefaultLimit); err != nil {
		return p, err
	}
	p.Limit = min(p.Limit, MaxLimit)
	if p.Page > maxPage {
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
