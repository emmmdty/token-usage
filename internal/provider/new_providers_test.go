package provider

import (
	"encoding/json"
	"strings"
	"testing"
)

func f(v float64) *float64 { return &v }

func TestBLWindow(t *testing.T) {
	w := blWindow(&blQuota{UsedQuota: f(30), TotalQuota: f(100), Percentage: f(0.3)})
	if w.Status != "ok" || w.Percent != 30 {
		t.Fatalf("blWindow = %+v", w)
	}
	w = blWindow(&blQuota{Percentage: f(42)})
	if w.Percent != 42 {
		t.Fatalf("blWindow percent = %+v", w)
	}
}

func TestMmOAuthWindow(t *testing.T) {
	w := mmOAuthWindow(json.RawMessage(`"36%"`), json.RawMessage(`"100%"`), nil, nil, nil)
	if w.Status != "ok" || w.Percent != 36 {
		t.Fatalf("mmOAuthWindow = %+v", w)
	}
	status := 3
	w = mmOAuthWindow(nil, nil, nil, &status, nil)
	if w.Status != StatusNone {
		t.Fatalf("unlimited status = %+v", w)
	}
}

func TestKimiCodeWindow(t *testing.T) {
	w := kimiCodeWindow(&kimiCodeQuota{UsedRatio: json.RawMessage(`0.25`)})
	if w.Status != "ok" || w.Percent != 25 {
		t.Fatalf("kimiCodeWindow = %+v", w)
	}
}

func TestDSHBalanceNote(t *testing.T) {
	note := dshBalanceNote([]dshWallet{{Currency: "CNY", Balance: "10.70"}}, []dshWallet{{Currency: "CNY", Balance: "1.00"}})
	if !strings.Contains(note, "10.70") || !strings.Contains(note, "1.00") {
		t.Fatalf("dshBalanceNote = %q", note)
	}
}
