package domainkit

import "testing"

func TestExactStockUnits(t *testing.T) {
	for _, c := range [][5]string{
		{"1.25", "TONNE", "KG", "", "1250"}, {"250", "ML", "L", "", "0.25"}, {"250", "L", "M3", "", "0.25"},
		{"2", "WEEK", "HOUR", "", "336"}, {"1", "DAY", "WEEK", "", ""}, {"3", "PAIR", "PIECE", "", "6"},
		{"48", "PIECE", "CARTON", "12", "4"}, {"12", "PIECE", "PACK", "5", ""}, {"5", "PIECE", "BAG", "5", ""},
		{"0.000001", "KG", "TONNE", "", ""}, {"1", "KG", "M3", "", ""}, {"1", "M2", "M", "", ""},
		{"1", "MONTH", "DAY", "", ""}, {"0.5", "CARTON", "PIECE", "", ""}, {"10", "UNKNOWN", "UNKNOWN", "", ""},
		{"999999999999999999", "TONNE", "KG", "", ""},
	} {
		got, ok := ConvertStock(c[0], c[1], c[2], c[3])
		if ok != (c[4] != "") || got.Result != c[4] {
			t.Errorf("%v got %+v %v", c, got, ok)
		}
	}
}
