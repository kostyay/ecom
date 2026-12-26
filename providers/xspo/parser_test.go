package xspo

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/kostyay/ecom/provider"
)

func document(t *testing.T) searchDocument {
	t.Helper()
	var doc searchDocument
	if err := json.Unmarshal(fixture(t, "search.json"), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestProductPricesAndURLs(t *testing.T) {
	doc := document(t)
	result, err := parseSearch(provider.ResourceResponse{Body: fixture(t, "search.json"), RetrievedAt: captureTime}, 1, "EUR")
	if err != nil {
		t.Fatal(err)
	}
	first, second := result.Items[0], result.Items[1]
	if first.ID != "67408" || first.Brand != "Atomic" || first.Price.Amount != "34.95" || first.Price.Display != "34,95 €" || first.OriginalPrice != nil || !strings.HasSuffix(first.URL, "189364") || !strings.HasPrefix(first.ImageURL, "https://cdn.xspo.de/") || second.OriginalPrice == nil || second.OriginalPrice.Amount != "650.00" {
		t.Fatalf("first=%+v second=%+v", first, second)
	}
	for name, mutate := range map[string]func(*product){
		"ID":              func(p *product) { p.Key = "" },
		"name":            func(p *product) { p.Name = " " },
		"foreign host":    func(p *product) { p.Link.Href = "https://evil.example/product" },
		"credentials":     func(p *product) { p.Link.Href = "https://secret@www.xspo.de/product" },
		"insecure":        func(p *product) { p.Link.Href = "http://www.xspo.de/product" },
		"home":            func(p *product) { p.Link.Href = baseURL + "/" },
		"missing price":   func(p *product) { p.ActiveVariants[0].Price.Amount = nil },
		"negative":        func(p *product) { p.ActiveVariants[0].Price.Amount = new(int64(-1)) },
		"precision":       func(p *product) { p.ActiveVariants[0].Price.Precision = new(3) },
		"currency":        func(p *product) { p.ActiveVariants[0].Price.Currency = "USD" },
		"reference":       func(p *product) { p.ActiveVariants[0].Price.Ref = new(int64(-1)) },
		"lower reference": func(p *product) { p.ActiveVariants[0].Price.Ref = new(int64(100)) },
	} {
		t.Run(name, func(t *testing.T) {
			var p product
			if err := json.Unmarshal(doc.Items[0], &p); err != nil {
				t.Fatal(err)
			}
			mutate(&p)
			if _, ok := parseProduct(p, captureTime); ok {
				t.Fatal("invalid product accepted")
			}
		})
	}
	var p product
	if err := json.Unmarshal(doc.Items[1], &p); err != nil {
		t.Fatal(err)
	}
	// Synthetic variants exercise the storefront's minimum-price rule.
	p.ActiveVariants = append(p.ActiveVariants, p.ActiveVariants[0])
	p.ActiveVariants[1].Price.Amount = new(int64(49995))
	p.ActiveVariants[1].Price.Ref = new(int64(60000))
	item, ok := parseProduct(p, captureTime)
	if !ok || item.Price.Amount != "499.95" || item.Price.Display != "ab 499,95 €" || item.OriginalPrice.Amount != "600.00" || item.PriceRange == nil || item.PriceRange.Minimum.Amount != "499.95" || item.PriceRange.Maximum.Amount != "579.95" || string(item.ProviderData[Name]) != `{"starting_price":true}` {
		t.Fatalf("range=%+v item=%+v", item.PriceRange, item)
	}
	p.ActiveVariants = nil
	item, ok = parseProduct(p, captureTime)
	if !ok || item.Price.Amount != "579.95" || item.PriceRange != nil {
		t.Fatalf("listing price fallback=%+v", item)
	}
}

func TestMoneyWithoutFloatRounding(t *testing.T) {
	for _, test := range []struct {
		amount int64
		want   string
	}{
		{0, "0.00"}, {5, "0.05"}, {100, "1.00"}, {3495, "34.95"}, {9223372036854775807, "92233720368547758.07"},
	} {
		m := money(price{Amount: &test.amount, Precision: new(2), Currency: "EUR"})
		if m == nil || m.Amount != test.want || m.Validate() != nil {
			t.Fatalf("money(%d)=%+v", test.amount, m)
		}
	}
	for _, raw := range []string{`{"amount":3.495,"currency":"EUR","precision":2}`, `{"amount":1e3,"currency":"EUR","precision":2}`, `{"amount":9223372036854775808,"currency":"EUR","precision":2}`} {
		var p price
		if json.Unmarshal([]byte(raw), &p) == nil {
			t.Fatalf("non-integer or overflowing price accepted: %s", raw)
		}
	}
}

func TestInvalidMetadataAndPartialParsing(t *testing.T) {
	for name, mutate := range map[string]func(*searchDocument){
		"missing total":  func(d *searchDocument) { d.Total = nil },
		"negative total": func(d *searchDocument) { d.Total = new(-1) },
		"missing items":  func(d *searchDocument) { d.Items = nil },
		"wrong page":     func(d *searchDocument) { d.Page.Current = 2 },
		"wrong size":     func(d *searchDocument) { d.Page.Limit = 24 },
		"missing last":   func(d *searchDocument) { d.Page.Last = nil },
		"wrong last":     func(d *searchDocument) { d.Page.Last = new(16) },
		"missing next":   func(d *searchDocument) { d.Page.Next = nil },
		"wrong next":     func(d *searchDocument) { d.Page.Next = new(3) },
		"wrong prev":     func(d *searchDocument) { d.Page.Prev = new(1) },
		"wrong count":    func(d *searchDocument) { d.Items = d.Items[:1] },
	} {
		t.Run(name, func(t *testing.T) {
			doc := document(t)
			mutate(&doc)
			body, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := parseSearch(provider.ResourceResponse{Body: body}, 1, "EUR"); !errors.Is(err, provider.ErrorCodeInvalidProviderResult) {
				t.Fatal(err)
			}
		})
	}
	for _, body := range []string{`{}`, `null`, `<html>secret challenge</html>`} {
		_, err := parseSearch(provider.ResourceResponse{Body: []byte(body)}, 1, "EUR")
		if !errors.Is(err, provider.ErrorCodeInvalidProviderResult) || strings.Contains(err.Error(), "secret") {
			t.Fatal(err)
		}
	}
	doc := document(t)
	doc.Items[1], doc.Items[2] = doc.Items[0], json.RawMessage(`{"key":false}`)
	body, _ := json.Marshal(doc)
	result, err := parseSearch(provider.ResourceResponse{Body: body}, 1, "EUR")
	if err != nil || len(result.Items) != 10 || len(result.Warnings) != 1 || result.Warnings[0].Code != provider.WarningCodePartialParsing || *result.Warnings[0].FoundCount != 12 || *result.Warnings[0].ParsedCount != 10 {
		t.Fatalf("partial=%+v err=%v", result, err)
	}
	for i := range doc.Items {
		doc.Items[i] = json.RawMessage(`{}`)
	}
	body, _ = json.Marshal(doc)
	if _, err := parseSearch(provider.ResourceResponse{Body: body}, 1, "EUR"); !errors.Is(err, provider.ErrorCodeInvalidProviderResult) {
		t.Fatal(err)
	}
	if _, err := parseSearch(provider.ResourceResponse{Body: fixture(t, "last.json")}, 18, "EUR"); !errors.Is(err, provider.ErrorCodeInvalidProviderResult) {
		t.Fatal("out-of-range page accepted:", err)
	}
}
