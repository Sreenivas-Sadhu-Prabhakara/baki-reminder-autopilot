package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/baki-reminder-autopilot/internal/baki"
)

func newTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "book.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": {Data: []byte("<title>Baki</title>")}}
	srv := httptest.NewServer(NewServer(store, ui))
	t.Cleanup(srv.Close)
	return srv, path
}

func call(t *testing.T, srv *httptest.Server, method, path, body string, want int) []byte {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("%s %s: status %d, want %d: %s", method, path, resp.StatusCode, want, raw)
	}
	return raw
}

func TestFlow(t *testing.T) {
	srv, path := newTestServer(t)

	// settings: the state's own settings echoed back with a shop and UPI ID
	var state struct {
		Settings map[string]any `json:"settings"`
	}
	if err := json.Unmarshal(call(t, srv, "GET", "/api/state", "", 200), &state); err != nil {
		t.Fatal(err)
	}
	state.Settings["shop"] = "Lakshmi Stores"
	state.Settings["upiVpa"] = "lakshmi.stores@okaxis"
	body, _ := json.Marshal(map[string]any{"settings": state.Settings, "minBalance": "100"})
	call(t, srv, "PUT", "/api/settings", string(body), 200)

	bad := map[string]any{}
	for k, v := range state.Settings {
		bad[k] = v
	}
	bad["upiVpa"] = "not-a-vpa"
	body, _ = json.Marshal(map[string]any{"settings": bad})
	call(t, srv, "PUT", "/api/settings", string(body), 400)

	var c struct{ ID, Phone string }
	raw := call(t, srv, "PUT", "/api/customer", `{"name":"Ramesh Gowda","phone":"98450 12345","lang":"kn","channel":"whatsapp"}`, 200)
	if err := json.Unmarshal(raw, &c); err != nil || c.Phone != "919845012345" {
		t.Fatalf("customer %s", raw)
	}
	call(t, srv, "PUT", "/api/customer", `{"name":"X","phone":"123","lang":"en","channel":"sms"}`, 400)
	call(t, srv, "PUT", "/api/customer", `{"name":"X","phone":"9845012399","lang":"en","channel":"sms","balance":5}`, 400)

	call(t, srv, "POST", "/api/entry", `{"customerId":"`+c.ID+`","on":"2026-03-02","kind":"credit","amount":"450.50"}`, 200)
	call(t, srv, "POST", "/api/entry", `{"customerId":"`+c.ID+`","on":"2026-03-02","kind":"credit","amount":"4.505"}`, 400)

	// changing market with a customer on the book is refused
	bad["upiVpa"] = "lakshmi.stores@okaxis"
	bad["market"] = "PH"
	body, _ = json.Marshal(map[string]any{"settings": bad})
	call(t, srv, "PUT", "/api/settings", string(body), 400)

	var out struct {
		Due []struct {
			Name, Message, WhatsAppURL, PayKind string
			Plan                                struct{ Stage int }
		}
		Warnings []string
	}
	if err := json.Unmarshal(call(t, srv, "GET", "/api/outbox?asOf=2026-03-09", "", 200), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Due) != 1 || out.Due[0].PayKind != "upi" || !strings.Contains(out.Due[0].Message, "₹450.50") ||
		!strings.Contains(out.Due[0].Message, "ನಮಸ್ಕಾರ Ramesh") || len(out.Warnings) != 0 {
		t.Fatalf("outbox %+v", out)
	}

	csv := string(call(t, srv, "GET", "/api/outbox.csv?asOf=2026-03-09", "", 200))
	if !strings.HasPrefix(csv, "phone,name,") || !strings.Contains(csv, "+919845012345") {
		t.Fatalf("csv %s", csv)
	}

	svg := string(call(t, srv, "GET", "/api/qr.svg?customer="+c.ID, "", 200))
	if !strings.HasPrefix(svg, "<svg") {
		t.Fatalf("svg %.40s", svg)
	}
	png := call(t, srv, "GET", "/api/qr.png?customer="+c.ID, "", 200)
	if string(png[1:4]) != "PNG" {
		t.Fatal("not a PNG")
	}
	call(t, srv, "GET", "/api/qr.png?customer=nope", "", 404)

	call(t, srv, "POST", "/api/nudge", `{"customerId":"`+c.ID+`","asOf":"2026-03-05"}`, 409)
	call(t, srv, "POST", "/api/nudge", `{"customerId":"`+c.ID+`","asOf":"2026-03-09"}`, 200)
	call(t, srv, "POST", "/api/nudge", `{"customerId":"`+c.ID+`","asOf":"2026-03-09"}`, 409)
	if err := json.Unmarshal(call(t, srv, "GET", "/api/outbox?asOf=2026-03-09", "", 200), &out); err != nil || len(out.Due) != 0 {
		t.Fatalf("after sending: %+v %v", out, err)
	}
	call(t, srv, "DELETE", "/api/nudge?customer="+c.ID, "", 200)

	var tpls []struct {
		DLT, WhatsApp string
		SegmentsSms   struct{ Encoding string }
	}
	if err := json.Unmarshal(call(t, srv, "GET", "/api/templates?lang=en", "", 200), &tpls); err != nil || len(tpls) != 3 {
		t.Fatalf("templates %v", err)
	}
	if !strings.Contains(tpls[0].DLT, "{#var#}") || !strings.Contains(tpls[0].WhatsApp, "{{1}}") || tpls[0].SegmentsSms.Encoding != "GSM-7" {
		t.Fatalf("templates %+v", tpls[0])
	}
	call(t, srv, "GET", "/api/templates?lang=xx", "", 400)

	// cannot delete an open account
	call(t, srv, "DELETE", "/api/customer?id="+c.ID, "", 400)

	// the file on disk is owner-only and reloads to the same book
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("data file mode %v", info.Mode().Perm())
	}
	again, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	var name, shop string
	var minBal int64
	again.Read(func(b *baki.Book) {
		name, shop, minBal = b.Customers[0].Name, b.Settings.Shop, b.Settings.Cadence.MinBalanceMinor
	})
	if name != "Ramesh Gowda" || shop != "Lakshmi Stores" || minBal != 10000 {
		t.Fatalf("reloaded %q %q %d", name, shop, minBal)
	}
}

func TestStateAndHeaders(t *testing.T) {
	srv, _ := newTestServer(t)
	resp, err := http.Get(srv.URL + "/api/state?asOf=2026-13-01")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Fatalf("bad date: %d", resp.StatusCode)
	}
	resp, err = http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("headers %v", resp.Header)
	}
	call(t, srv, "PUT", "/api/customer", `not json`, 400)
}

func TestFailedWriteLeavesBookUnchanged(t *testing.T) {
	srv, path := newTestServer(t)
	call(t, srv, "PUT", "/api/customer", `{"name":"A","phone":"9845012345","lang":"en","channel":"sms"}`, 200)
	before, _ := os.ReadFile(path)
	call(t, srv, "PUT", "/api/customer", `{"name":"B","phone":"9845012345","lang":"en","channel":"sms"}`, 400)
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("a refused write changed the file")
	}
}
