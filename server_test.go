package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func newTestServer(t *testing.T, path string) *Server {
	t.Helper()
	st, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(st, fstest.MapFS{"index.html": {Data: []byte("ui")}})
	s.now = func() time.Time { return time.Date(2027, 1, 5, 9, 0, 0, 0, time.Local) }
	return s
}

func call(t *testing.T, s *Server, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestFullFlowOverHTTPAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.json")
	s := newTestServer(t, path)
	steps := []struct{ method, path, body string }{
		{"PUT", "/api/payee", `{"property":"Hill View","upiId":"hillview@okbank","upiName":"Asha Rao"}`},
		{"POST", "/api/policy", `{"name":"Rooms","currency":"INR","depositMode":"fixed","depositFixed":"2,500","tiers":[{"minDays":7,"refundPct":100},{"minDays":2,"refundPct":50}],"lateRefundPct":0,"noShowRefundPct":0}`},
		{"POST", "/api/booking", `{"policyVersion":1,"guest":"Ravi","phone":"+91 98450 12345","checkIn":"2027-01-20","total":"10,000"}`},
	}
	for _, st := range steps {
		if code, out := call(t, s, st.method, st.path, st.body); code != 200 {
			t.Fatalf("%s %s: %d %v", st.method, st.path, code, out)
		}
	}
	_, state := call(t, s, "GET", "/api/state", "")
	b := state["bookings"].([]any)[0].(map[string]any)["booking"].(map[string]any)
	code := b["policyCode"].(string)
	for _, body := range []string{
		`{"ref":"B-0001","code":"` + code + `","channel":"whatsapp","words":"AGREE","on":"2027-01-05"}`,
	} {
		if c, out := call(t, s, "POST", "/api/consent", body); c != 200 {
			t.Fatal(out)
		}
	}
	if c, out := call(t, s, "POST", "/api/payment", `{"ref":"B-0001","amount":"25,00","method":"upi","reference":"U1","on":"2027-01-05"}`); c != 400 || !strings.Contains(out["error"].(string), "25,00") {
		t.Fatalf("a misplaced comma must be refused, naming what was typed: %d %v", c, out)
	}
	if c, out := call(t, s, "POST", "/api/payment", `{"ref":"B-0001","amount":"2,500","method":"upi","reference":"U1","on":"2027-01-05"}`); c != 200 {
		t.Fatal(out)
	}
	if c, out := call(t, s, "POST", "/api/receipt", `{"payment":4}`); c != 200 {
		t.Fatal(out)
	}
	if c, _ := call(t, s, "POST", "/api/nonsense", `{}`); c != 404 {
		t.Fatal("unknown action")
	}
	if c, _ := call(t, s, "POST", "/api/payment", `{"ref":"B-0001","extraField":1}`); c != 400 {
		t.Fatal("unknown fields must be refused")
	}
	// Restart: everything is still there and the chain verifies.
	s2 := newTestServer(t, path)
	_, state = call(t, s2, "GET", "/api/state", "")
	if !state["chain"].(map[string]any)["ok"].(bool) || len(state["entries"].([]any)) != 5 {
		t.Fatalf("after restart: %v", state["chain"])
	}
	c, r := call(t, s2, "GET", "/api/receipt?no=1", "")
	if c != 200 || r["amount"] != "₹2,500.00" || r["consent"] == nil {
		t.Fatalf("%d %v", c, r)
	}
	// A payee change keeps the booking's own copy and says how many keep it.
	_, out := call(t, s2, "PUT", "/api/payee", `{"property":"Hill View","upiId":"new@okbank","upiName":"Asha Rao"}`)
	if out["keptOld"].(float64) != 1 {
		t.Fatalf("%v", out)
	}
	_, state = call(t, s2, "GET", "/api/state", "")
	if !strings.Contains(state["bookings"].([]any)[0].(map[string]any)["message"].(string), "hillview@okbank") {
		t.Fatal("an earlier booking's message changed with the payee")
	}
}

func TestFailedActionLeavesTheFileAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.json")
	s := newTestServer(t, path)
	call(t, s, "POST", "/api/policy", `{"name":"Rooms","currency":"INR","depositMode":"percent","depositPct":20,"tiers":[],"lateRefundPct":0,"noShowRefundPct":0}`)
	before, _ := os.ReadFile(path)
	if c, _ := call(t, s, "POST", "/api/booking", `{"policyVersion":1,"guest":"Ravi","phone":"+919845012345","checkIn":"2027-01-20","total":"1000"}`); c != 400 {
		t.Fatal("a booking with no payee set must be refused")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("a refused action changed the data file")
	}
}

func TestDamagedDataFileIsRefused(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"empty": "", "cut": `{"payee":{"property":"x"},"ledger":{"entr`} {
		p := filepath.Join(dir, name+".json")
		_ = os.WriteFile(p, []byte(content), 0o600)
		if _, err := OpenStore(p); err == nil {
			t.Errorf("%s file opened as if it were a register", name)
		}
	}
	if _, err := OpenStore(filepath.Join(dir, "missing.json")); err != nil {
		t.Fatal("a missing file is a new register")
	}
}

func TestEditedFileOpensButReportsTheBreak(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.json")
	s := newTestServer(t, path)
	call(t, s, "POST", "/api/policy", `{"name":"Rooms","currency":"INR","depositMode":"percent","depositPct":20,"tiers":[],"lateRefundPct":0,"noShowRefundPct":0}`)
	raw, _ := os.ReadFile(path)
	_ = os.WriteFile(path, bytes.Replace(raw, []byte(`"depositPct": 20`), []byte(`"depositPct": 10`), 1), 0o600)
	s2 := newTestServer(t, path)
	_, state := call(t, s2, "GET", "/api/state", "")
	ch := state["chain"].(map[string]any)
	if ch["ok"].(bool) || ch["at"].(float64) != 1 {
		t.Fatalf("an edited file must report the broken entry: %v", ch)
	}
	if c, _ := call(t, s2, "POST", "/api/policy", `{"name":"R2","currency":"INR","depositMode":"percent","depositPct":20,"tiers":[],"lateRefundPct":0,"noShowRefundPct":0}`); c != 400 {
		t.Fatal("a broken register accepted a new entry")
	}
}
