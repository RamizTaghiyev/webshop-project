package payments

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeXsolla serves canned Catalog API answers and records what it was sent.
func fakeXsolla(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var calls []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/project/44056/items/virtual_items", func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, "catalog "+r.URL.Query().Get("offset"))
		if r.URL.Query().Get("offset") == "0" {
			io.WriteString(w, `{"has_more":true,"items":[
			  {"sku":"lootbox_0","name":" Loot Box ","description":"A box","image_url":"https://cdn/x.png","price":{"amount":"9.99","currency":"USD"},"can_be_bought":true,"is_free":false},
			  {"sku":"vc_only","name":"VC","price":null,"can_be_bought":true,"is_free":false},
			  {"sku":"free","name":"Free","price":null,"can_be_bought":true,"is_free":true}]}`)
			return
		}
		io.WriteString(w, `{"has_more":false,"items":[{"sku":"yen","name":"Yen","price":{"amount":"500.00","currency":"jpy"},"can_be_bought":true}]}`)
	})
	mux.HandleFunc("PUT /v2/project/44056/cart/fill", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		calls = append(calls, "fill "+r.Header.Get("x-unauthorized-id")+" "+string(b))
		io.WriteString(w, `{"cart_id":"current","price":{"amount":"11.00","currency":"USD"}}`)
	})
	mux.HandleFunc("POST /v2/project/44056/payment/cart", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		calls = append(calls, "pay "+r.Header.Get("x-unauthorized-id")+" "+string(b))
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"token":"tok+1","order_id":824973993}`)
	})
	mux.HandleFunc("GET /v2/project/44056/order/{id}", func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, "order "+r.PathValue("id")+" "+r.Header.Get("x-unauthorized-id"))
		switch r.PathValue("id") {
		case "1":
			io.WriteString(w, `{"order_id":1,"status":"done"}`)
		case "2":
			io.WriteString(w, `{"order_id":2,"status":"weird"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"statusCode":404,"errorCode":9001,"errorMessage":"[0401-9001]: Order not found"}`)
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestXsollaClient(t *testing.T) {
	srv, calls := fakeXsolla(t)
	x := NewXsolla(XsollaConfig{ProjectID: XsollaDemoProject, Sandbox: true, APIURL: srv.URL + "/",
		ReturnURL: "http://shop/checkout/success?order_id={order_id}"})
	ctx := context.Background()

	items, err := x.Catalog(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []CatalogItem{
		{SKU: "lootbox_0", Name: "Loot Box", Description: "A box", ImageURL: "https://cdn/x.png", PriceMinor: 999, Currency: "USD"},
		{SKU: "yen", Name: "Yen", PriceMinor: 500, Currency: "JPY"},
	}
	if len(items) != 2 || items[0] != want[0] || items[1] != want[1] {
		t.Fatalf("catalog = %+v", items)
	}

	sess, err := x.CreateSession(ctx, SessionRequest{OrderID: "order-1", Currency: "USD",
		Items: []Item{{SKU: "lootbox_0", PriceMinor: 999}, {SKU: "booster", PriceMinor: 101}}})
	if err != nil {
		t.Fatal(err)
	}
	if sess.ProviderOrderID != "824973993" || sess.TotalMinor != 1100 || sess.Currency != "USD" ||
		sess.URL != "https://sandbox-secure.xsolla.com/paystation4/?token=tok%2B1" {
		t.Fatalf("session = %+v", sess)
	}

	if s, err := x.OrderStatus(ctx, "order-1", "1"); err != nil || s != StatusDone || !s.Paid() {
		t.Fatalf("status = %q, %v", s, err)
	}
	if _, err := x.OrderStatus(ctx, "order-1", "404"); !errors.Is(err, ErrUnknownOrder) {
		t.Fatalf("unknown order err = %v", err)
	}
	if _, err := x.OrderStatus(ctx, "order-1", "2"); err == nil {
		t.Fatal("unexpected status accepted")
	}

	got := strings.Join(*calls, "\n")
	for _, w := range []string{
		"catalog 0", "catalog 50",
		`fill order-1 {"items":[{"sku":"lootbox_0","quantity":1},{"sku":"booster","quantity":1}]}`,
		"order 1 order-1",
	} {
		if !strings.Contains(got, w) {
			t.Errorf("calls missing %q:\n%s", w, got)
		}
	}
	// The payment request is sandboxed and carries our return URL.
	for _, c := range *calls {
		if rest, ok := strings.CutPrefix(c, "pay order-1 "); ok {
			var body struct {
				Sandbox  bool
				Settings struct {
					ReturnURL string `json:"return_url"`
				}
			}
			json.Unmarshal([]byte(rest), &body)
			if !body.Sandbox || body.Settings.ReturnURL != "http://shop/checkout/success?order_id=order-1" {
				t.Fatalf("pay body = %s", rest)
			}
		}
	}
}

func TestXsollaErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		io.WriteString(w, `{"statusCode":422,"errorCode":1102,"errorMessage":"[0401-1102]: Item not found"}`)
	}))
	defer srv.Close()
	x := NewXsolla(XsollaConfig{ProjectID: "44056", APIURL: srv.URL})
	_, err := x.CreateSession(context.Background(), SessionRequest{OrderID: "o", Items: []Item{{SKU: "nope"}}})
	if err == nil || !strings.Contains(err.Error(), "Item not found") || !strings.Contains(err.Error(), "422") {
		t.Fatalf("err = %v", err)
	}
}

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
		got, err := parseAmount(tc.in, tc.cur)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("parseAmount(%q, %s) = %d, %v", tc.in, tc.cur, got, err)
		}
	}
}

func TestFormatAmount(t *testing.T) {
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
		if got := FormatAmount(tt.minor, tt.currency); got != tt.want {
			t.Errorf("FormatAmount(%d, %s) = %q, want %q", tt.minor, tt.currency, got, tt.want)
		}
		if tt.minor >= 0 {
			amount, _, _ := strings.Cut(tt.want, " ")
			if back, err := parseAmount(amount, tt.currency); err != nil || back != tt.minor {
				t.Errorf("parseAmount(%q) = %d, %v", amount, back, err)
			}
		}
	}
}
