package payments

// Xsolla Pay Station through the client-side Catalog (Store) API, as a guest.
//
// It works against a project we don't own, such as Xsolla's public demo project,
// with no API key and nothing changed on Xsolla's side:
//
//	GET  /v2/project/{project}/items/virtual_items   catalog (public)
//	PUT  /v2/project/{project}/cart/fill             guest cart  ┐ header x-unauthorized-id:
//	POST /v2/project/{project}/payment/cart          token       │ our order id (the buyer's
//	GET  /v2/project/{project}/order/{order_id}      status      ┘ guest id)
//
// A project we don't own can't send us webhooks, so payments are found by polling
// the order status (see internal/api/checkout).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultXsollaAPI is the Catalog (Store) API base URL.
	DefaultXsollaAPI = "https://store.xsolla.com/api"
	// XsollaDemoProject is Xsolla's public demo project (real-money items in USD).
	XsollaDemoProject = "44056"

	payStationURL        = "https://secure.xsolla.com/paystation4/?token="
	payStationSandboxURL = "https://sandbox-secure.xsolla.com/paystation4/?token="
	guestHeader          = "x-unauthorized-id"
	maxResponseBody      = 4 << 20
)

// XsollaConfig configures the Xsolla client.
type XsollaConfig struct {
	ProjectID string
	// Sandbox opens the sandbox Pay Station (test cards, no real money).
	Sandbox bool
	// APIURL defaults to DefaultXsollaAPI (tests point it at a local server).
	APIURL string
	// ReturnURL is where Pay Station sends the buyer afterwards; "{order_id}" is
	// replaced with our order id.
	ReturnURL string
}

type Xsolla struct {
	cfg  XsollaConfig
	base string // .../v2/project/{project}
	http *http.Client
}

func NewXsolla(cfg XsollaConfig) *Xsolla {
	api := strings.TrimRight(cfg.APIURL, "/")
	if api == "" {
		api = DefaultXsollaAPI
	}
	return &Xsolla{
		cfg:  cfg,
		base: api + "/v2/project/" + url.PathEscape(cfg.ProjectID),
		http: &http.Client{Timeout: 15 * time.Second},
	}
}

type xsollaPrice struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

func (x *Xsolla) CreateSession(ctx context.Context, req SessionRequest) (Session, error) {
	type cartItem struct {
		SKU      string `json:"sku"`
		Quantity int    `json:"quantity"`
	}
	fill := struct {
		Items []cartItem `json:"items"`
	}{}
	for _, it := range req.Items {
		fill.Items = append(fill.Items, cartItem{SKU: it.SKU, Quantity: 1})
	}
	var cart struct {
		Price *xsollaPrice `json:"price"`
	}
	if err := x.do(ctx, http.MethodPut, "/cart/fill", req.OrderID, fill, &cart); err != nil {
		return Session{}, fmt.Errorf("xsolla: fill cart: %w", err)
	}
	if cart.Price == nil {
		return Session{}, errors.New("xsolla: cart has no real-money price")
	}
	total, err := parseAmount(cart.Price.Amount, cart.Price.Currency)
	if err != nil {
		return Session{}, fmt.Errorf("xsolla: cart price: %w", err)
	}

	pay := map[string]any{"sandbox": x.cfg.Sandbox}
	if x.cfg.ReturnURL != "" {
		pay["settings"] = map[string]any{"return_url": strings.ReplaceAll(x.cfg.ReturnURL, "{order_id}", url.QueryEscape(req.OrderID))}
	}
	var tok struct {
		Token   string `json:"token"`
		OrderID int64  `json:"order_id"`
	}
	if err := x.do(ctx, http.MethodPost, "/payment/cart", req.OrderID, pay, &tok); err != nil {
		return Session{}, fmt.Errorf("xsolla: create payment token: %w", err)
	}
	if tok.Token == "" || tok.OrderID == 0 {
		return Session{}, errors.New("xsolla: payment token response is missing token or order_id")
	}
	page := payStationURL
	if x.cfg.Sandbox {
		page = payStationSandboxURL
	}
	return Session{
		ProviderOrderID: strconv.FormatInt(tok.OrderID, 10),
		URL:             page + url.QueryEscape(tok.Token),
		TotalMinor:      total,
		Currency:        strings.ToUpper(cart.Price.Currency),
	}, nil
}

func (x *Xsolla) OrderStatus(ctx context.Context, orderID, providerOrderID string) (OrderStatus, error) {
	var o struct {
		Status string `json:"status"`
	}
	err := x.do(ctx, http.MethodGet, "/order/"+url.PathEscape(providerOrderID), orderID, nil, &o)
	var he *httpStatusError
	if errors.As(err, &he) && he.status == http.StatusNotFound {
		return "", ErrUnknownOrder
	}
	if err != nil {
		return "", fmt.Errorf("xsolla: order %s: %w", providerOrderID, err)
	}
	switch s := OrderStatus(o.Status); s {
	case StatusNew, StatusPaid, StatusDone, StatusCanceled, StatusExpired:
		return s, nil
	default:
		return "", fmt.Errorf("xsolla: order %s: unexpected status %q", providerOrderID, o.Status)
	}
}

func (x *Xsolla) Catalog(ctx context.Context) ([]CatalogItem, error) {
	var out []CatalogItem
	const page = 50
	for offset := 0; ; offset += page {
		var res struct {
			HasMore bool `json:"has_more"`
			Items   []struct {
				SKU         string       `json:"sku"`
				Name        string       `json:"name"`
				Description string       `json:"description"`
				ImageURL    string       `json:"image_url"`
				Price       *xsollaPrice `json:"price"`
				CanBeBought bool         `json:"can_be_bought"`
				IsFree      bool         `json:"is_free"`
			} `json:"items"`
		}
		path := fmt.Sprintf("/items/virtual_items?limit=%d&offset=%d", page, offset)
		if err := x.do(ctx, http.MethodGet, path, "", nil, &res); err != nil {
			return nil, fmt.Errorf("xsolla: catalog: %w", err)
		}
		for _, it := range res.Items {
			// Only items sold for real money (not free, not virtual-currency only).
			if !it.CanBeBought || it.IsFree || it.Price == nil || it.SKU == "" {
				continue
			}
			minor, err := parseAmount(it.Price.Amount, it.Price.Currency)
			if err != nil || minor <= 0 {
				continue
			}
			out = append(out, CatalogItem{
				SKU: it.SKU, Name: strings.TrimSpace(it.Name), Description: strings.TrimSpace(it.Description),
				ImageURL: it.ImageURL, PriceMinor: minor, Currency: strings.ToUpper(it.Price.Currency),
			})
		}
		if !res.HasMore || len(res.Items) == 0 {
			return out, nil
		}
	}
}

// httpStatusError is a non-2xx answer from Xsolla.
type httpStatusError struct {
	status int
	body   string
}

func (e *httpStatusError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.status, e.body) }

// do sends a JSON request (body may be nil) as guest buyerID ("" for none) and
// decodes the JSON answer into out.
func (x *Xsolla) do(ctx context.Context, method, path, buyerID string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, x.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if buyerID != "" {
		req.Header.Set(guestHeader, buyerID)
	}
	res, err := x.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBody))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		var e struct {
			ErrorMessage string `json:"errorMessage"`
		}
		msg := strings.TrimSpace(string(raw))
		if json.Unmarshal(raw, &e) == nil && e.ErrorMessage != "" {
			msg = e.ErrorMessage
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return &httpStatusError{status: res.StatusCode, body: msg}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

// currencyDecimals lists ISO 4217 currencies whose minor unit isn't 1/100.
var currencyDecimals = map[string]int{
	"BIF": 0, "CLP": 0, "DJF": 0, "GNF": 0, "ISK": 0, "JPY": 0, "KMF": 0, "KRW": 0, "PYG": 0,
	"RWF": 0, "UGX": 0, "VND": 0, "VUV": 0, "XAF": 0, "XOF": 0, "XPF": 0,
	"BHD": 3, "IQD": 3, "JOD": 3, "KWD": 3, "LYD": 3, "OMR": 3, "TND": 3,
}

// FormatAmount prints minor units as a decimal with the currency's precision
// ("12.00 USD", "500 JPY", "1.250 KWD"); the inverse of parseAmount.
func FormatAmount(minor int64, currency string) string {
	dec, ok := currencyDecimals[strings.ToUpper(currency)]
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

// parseAmount turns a decimal string ("9.99", "11.0000") into minor units of
// currency. Digits beyond the currency's precision must be zero.
func parseAmount(s, currency string) (int64, error) {
	dec, ok := currencyDecimals[strings.ToUpper(currency)]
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
