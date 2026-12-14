package domain

import (
	"encoding/json"
	"testing"
)

func TestMoney(t *testing.T) {
	for _, tt := range []struct {
		input string
		cents Money
		ok    bool
	}{{"0", 0, true}, {"0.1", 10, true}, {"125.50", 12550, true}, {"100000000000", MaxMoney, true}, {"100000000000.01", 0, false}, {"0.001", 0, false}, {"-2", 0, false}, {"NaN", 0, false}, {"1e2", 0, false}, {"99999999999999999999999999", 0, false}} {
		t.Run(tt.input, func(t *testing.T) {
			got, e := ParseMoney(tt.input)
			if (e == nil) != tt.ok || (e == nil && got != tt.cents) {
				t.Fatalf("got %d,%v", got, e)
			}
		})
	}
	for _, raw := range []string{`null`, `"1.50"`, `{}`, `1.001`} {
		var m Money
		if json.Unmarshal([]byte(raw), &m) == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	var m Money
	if e := json.Unmarshal([]byte(`0.29`), &m); e != nil || m != 29 {
		t.Fatal(m, e)
	}
	b, _ := json.Marshal(m)
	if string(b) != "0.29" {
		t.Fatal(string(b))
	}
}
func TestTransactionValidation(t *testing.T) {
	valid := Transaction{Amount: 10, Category: "еда", Date: "2026-12-13"}
	for _, tt := range []struct {
		name   string
		change func(*Transaction)
		ok     bool
	}{{"valid", func(*Transaction) {}, true}, {"zero", func(t *Transaction) { t.Amount = 0 }, false}, {"empty category", func(t *Transaction) { t.Category = "" }, false}, {"spaces", func(t *Transaction) { t.Category = " food " }, false}, {"control", func(t *Transaction) { t.Category = "foo\nbar" }, false}, {"invalid date", func(t *Transaction) { t.Date = "2026-02-30" }, false}} {
		t.Run(tt.name, func(t *testing.T) {
			v := valid
			tt.change(&v)
			if (v.Validate() == nil) != tt.ok {
				t.Fatal(v)
			}
		})
	}
}
func TestPeriodAndBudget(t *testing.T) {
	for _, p := range [][3]string{{"2026-12-01", "2026-12-31", "ok"}, {"2026-12-13", "2026-12-13", "ok"}, {"2026-12-31", "2026-12-01", "bad"}, {"2026-13-01", "2026-12-01", "bad"}} {
		if (Period(p[0], p[1]) == nil) != (p[2] == "ok") {
			t.Fatal(p)
		}
	}
	if (Budget{Category: "food", Limit: 0}).Validate() == nil {
		t.Fatal("zero budget accepted")
	}
	if !Allowed(10, 20, 30) || Allowed(10, 21, 30) || Allowed(40, 1, 30) {
		t.Fatal("budget arithmetic")
	}
}
