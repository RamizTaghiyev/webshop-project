// Package money formats and parses amounts. Amounts are int64 minor units
// (price_minor) of a 3-letter ISO 4217 currency.
package money

import (
	"fmt"
	"strconv"
	"strings"
)

// decimals lists ISO 4217 currencies whose minor unit isn't 1/100.
var decimals = map[string]int{
	"BIF": 0, "CLP": 0, "DJF": 0, "GNF": 0, "ISK": 0, "JPY": 0, "KMF": 0, "KRW": 0, "PYG": 0,
	"RWF": 0, "UGX": 0, "VND": 0, "VUV": 0, "XAF": 0, "XOF": 0, "XPF": 0,
	"BHD": 3, "IQD": 3, "JOD": 3, "KWD": 3, "LYD": 3, "OMR": 3, "TND": 3,
}

// Format prints minor units as a decimal with the currency's precision
// ("12.00 USD", "500 JPY", "1.250 KWD"); the inverse of Parse.
func Format(minor int64, currency string) string {
	dec, ok := decimals[strings.ToUpper(currency)]
	if !ok {
		dec = 2
	}
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	if dec == 0 {
		return fmt.Sprintf("%s%d %s", sign, minor, currency)
	}
	unit := int64(1)
	for range dec {
		unit *= 10
	}
	return fmt.Sprintf("%s%d.%0*d %s", sign, minor/unit, dec, minor%unit, currency)
}

// Parse turns a decimal string ("9.99", "11.0000") into minor units of
// currency. Digits beyond the currency's precision must be zero.
func Parse(s, currency string) (int64, error) {
	dec, ok := decimals[strings.ToUpper(currency)]
	if !ok {
		dec = 2
	}
	whole, frac, _ := strings.Cut(strings.TrimSpace(s), ".")
	if whole == "" || strings.Trim(whole, "0123456789") != "" || strings.Trim(frac, "0123456789") != "" {
		return 0, fmt.Errorf("invalid amount %q", s)
	}
	if len(frac) > dec {
		if strings.Trim(frac[dec:], "0") != "" {
			return 0, fmt.Errorf("amount %q has more precision than %s allows", s, currency)
		}
		frac = frac[:dec]
	}
	frac += strings.Repeat("0", dec-len(frac))
	n, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid amount %q", s)
	}
	return n, nil
}
