package money

import (
	"strings"
	"testing"
)

func TestParseAmount(t *testing.T) {
	for _, tc := range []struct {
		in, cur string
		want    int64
		ok      bool
	}{
		{"9.99", "USD", 999, true},
		{"11.0000", "USD", 1100, true},
		{"100", "usd", 10000, true},
		{"0.5", "EUR", 50, true},
		{"500.00", "JPY", 500, true},
		{"1.234", "KWD", 1234, true},
		{"9.999", "USD", 0, false},
		{"-1.00", "USD", 0, false},
		{"", "USD", 0, false},
		{"1e3", "USD", 0, false},
	} {
		got, err := Parse(tc.in, tc.cur)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("Parse(%q, %s) = %d, %v", tc.in, tc.cur, got, err)
		}
	}
}

func TestFormat(t *testing.T) {
	for _, tt := range []struct {
		minor    int64
		currency string
		want     string
	}{
		{1200, "USD", "12.00 USD"},
		{5, "EUR", "0.05 EUR"},
		{500, "JPY", "500 JPY"},
		{1250, "KWD", "1.250 KWD"},
		{-199, "USD", "-1.99 USD"},
	} {
		if got := Format(tt.minor, tt.currency); got != tt.want {
			t.Errorf("Format(%d, %s) = %q, want %q", tt.minor, tt.currency, got, tt.want)
		}
		if tt.minor >= 0 {
			amount, _, _ := strings.Cut(tt.want, " ")
			if back, err := Parse(amount, tt.currency); err != nil || back != tt.minor {
				t.Errorf("Parse(%q) = %d, %v", amount, back, err)
			}
		}
	}
}
