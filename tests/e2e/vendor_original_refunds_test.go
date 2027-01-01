package e2e

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

type testOriginalRefund struct {
	Charge    string `json:"transaction"`
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
	Note      string `json:"merchant_note"`
	Confirmed bool   `json:"-"`
	Refused   bool   `json:"-"` // the bank of the payer did not take it
}

// Called with the test rail locked. A submit receipt is provisional. The
// independently fetched operation confirms the payment provider returned
// the money to the original instrument, never an arbitrary wallet.
func (d *paystackDouble) serveOriginalRefund(w http.ResponseWriter, r *http.Request, reply func(any)) bool {
	var id string
	var entry testOriginalRefund
	switch {
	case r.Method == "POST" && r.URL.Path == "/refund":
		if json.NewDecoder(r.Body).Decode(&entry) != nil || entry.Note == "" || entry.Amount <= 0 {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		original := d.charges[entry.Charge]
		if original == nil || original["status"] != "success" || original["currency"] != entry.Currency {
			w.WriteHeader(http.StatusConflict)
			return true
		}
		remaining := original["amount"].(int64)
		for _, existing := range d.refunds {
			if existing.Note == entry.Note {
				w.WriteHeader(http.StatusConflict)
				return true
			}
			if existing.Charge == entry.Charge {
				remaining -= existing.Amount
			}
		}
		if entry.Amount > remaining {
			w.WriteHeader(http.StatusConflict)
			return true
		}
		id = strconv.Itoa(len(d.refunds) + 1)
	case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/refund/"):
		id = strings.TrimPrefix(r.URL.Path, "/refund/")
		var found bool
		entry, found = d.refunds[id]
		if !found {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		entry.Confirmed = !entry.Refused
	default:
		return false
	}
	d.refunds[id] = entry
	number, _ := strconv.Atoi(id)
	state := "pending"
	if entry.Confirmed {
		state = "processed"
	} else if entry.Refused && r.Method == "GET" {
		state = "failed"
	}
	reply(map[string]any{"id": number, "integration": d.merchant, "domain": "test", "currency": entry.Currency, "amount": entry.Amount, "merchant_note": entry.Note, "status": state, "transaction": map[string]string{"reference": entry.Charge}})
	return true
}

func TestOriginalInstrumentRefundDouble(t *testing.T) {
	d := newPaystackDouble(t)
	d.mu.Lock()
	d.refunds = make(map[string]testOriginalRefund)
	d.mu.Unlock()
	call := func(method, path string, body any, expected int) map[string]any {
		t.Helper()
		wire, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), method, d.server.URL+path, bytes.NewReader(wire))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer sk_test_cross_e2e")
		res, err := d.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != expected {
			t.Fatalf("%s %s expected %d got %d", method, path, expected, res.StatusCode)
		}
		if expected != 200 {
			return nil
		}
		var result struct{ Data map[string]any }
		if err = json.NewDecoder(res.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		return result.Data
	}
	charge := "fixture-charge"
	call("POST", "/transaction/initialize", map[string]any{"reference": charge, "amount": 100, "currency": "NGN"}, 200)
	share := testOriginalRefund{Charge: charge, Amount: 60, Currency: "NGN", Note: "seller"}
	call("POST", "/refund", share, 409)
	if !d.pay(charge, "success") {
		t.Fatal("missing test charge")
	}
	d.settle(charge)
	first := call("POST", "/refund", share, 200)
	if first["status"] != "pending" || first["merchant_note"] != share.Note || first["transaction"].(map[string]any)["reference"] != charge {
		t.Fatal("wrong original charge binding")
	}
	call("POST", "/refund", share, 409)
	share.Note = "tax"
	call("POST", "/refund", share, 409)
	share.Amount = 40
	share.Currency = "USD"
	call("POST", "/refund", share, 409)
	share.Currency = "NGN"
	call("POST", "/refund", share, 200)
	call("GET", "/refund/3", nil, 404)
	for _, id := range []string{"1", "1", "2"} {
		if call("GET", "/refund/"+id, nil, 200)["status"] != "processed" {
			t.Fatal("unconfirmed original instrument")
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.refunds) != 2 || !d.refunds["1"].Confirmed || !d.refunds["2"].Confirmed {
		t.Fatal("duplicate return shares")
	}
}
