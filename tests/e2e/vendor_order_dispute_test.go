package e2e

import "time"

// Start from the first supplier's delivered line in the paid two-seller
// checkout. The other supplier's replacement and warranty remain untouched.
func (c *solarPurchase) exercisePaidDispute(sku string) {
	t := c.t
	t.Helper()
	root := solarCheckout + "/" + c.id
	path := root + "/order-disputes"
	orderID := c.orders[sku]
	read := func() (map[string]any, map[string]any) {
		t.Helper()
		group := c.request(c.buyer, "GET", root+"/orders", nil, 200)
		for _, raw := range group["orders"].([]any) {
			order := raw.(map[string]any)
			if order["id"] == orderID {
				return order, order["lines"].([]any)[0].(map[string]any)
			}
		}
		t.Fatal("missing paid order")
		return nil, nil
	}
	order, line := read()
	in := map[string]any{"action": "OPEN", "order_id": orderID, "line_id": line["id"], "order_version": order["version"], "reason": "DELIVERY", "detail": "Drop-off instructions were not followed at the original depot"}
	c.request(c.other, "POST", path, in, 404)
	opened := c.request(c.buyer, "POST", path, in, 200)
	if opened["state"] != "PENDING" || opened["line_id"] != line["id"] || opened["detail"] != nil {
		t.Fatal("wrong public dispute details", opened)
	}
	c.request(c.buyer, "POST", path, in, 409)
	id := opened["id"].(string)
	c.decideCase(c.openCase("ORDER_DISPUTE", "vendor-dispute:"+id), "UPHELD")
	var ack map[string]any
	eventually(t, 115*time.Second, "buyer receives independent dispute decision", func() bool {
		current, item := read()
		if current["state"] != order["state"] || item["id"] != line["id"] {
			t.Fatal("dispute changed original sale")
		}
		disputes, _ := item["disputes"].([]any)
		for _, value := range disputes {
			d := value.(map[string]any)
			if d["id"] != id || d["state"] != "UPHELD" {
				continue
			}
			if d["decision"] != "UPHELD" || d["detail"] != nil || d["admin_case"] != nil {
				t.Fatal("incorrect decision summary", d)
			}
			ack = map[string]any{"action": "ACKNOWLEDGE", "order_id": orderID, "line_id": line["id"], "order_version": current["version"], "dispute_id": id, "dispute_version": d["version"], "detail": "Delivery explanation received and accepted"}
			return true
		}
		return false
	})
	closed := c.request(c.buyer, "POST", path, ack, 200)
	if closed["state"] != "RESOLVED" || closed["resolved_at"] == nil || closed["id"] != id {
		t.Fatal("dispute was not acknowledged", closed)
	}
	c.request(c.buyer, "POST", path, ack, 409)
	t.Log("A paid delivery dispute reached independent Admin review and buyer acknowledgement")
}
