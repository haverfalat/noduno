package api

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"github.com/fasthttp/websocket"
	"github.com/gofiber/fiber/v3"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"noduno/internal/protocol"
	"noduno/internal/transport"
)

func TestInventory(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL for PostgreSQL")
	}
	db, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	schema := "test_" + rand.Text()
	if err = db.Exec("create schema " + schema).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("drop schema " + schema + " cascade")
	if err = db.Exec("set search_path to " + schema).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("create table groups (name text primary key)").Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(Schema).Error; err != nil {
		t.Fatal(err)
	}
	h := NewWithWebAdmin(db, t.TempDir())
	call := func(want int, token, method, path string, in, out any) {
		t.Helper()
		buf, _ := json.Marshal(in)
		r := httptest.NewRequest(method, path, bytes.NewReader(buf))
		r.Header.Set("Authorization", "Bearer "+token)
		w, err := h.Test(r, fiber.TestConfig{Timeout: 10 * time.Second, FailOnTimeout: true})
		if err != nil {
			t.Fatal(err)
		}
		defer w.Body.Close()
		if w.StatusCode != want {
			msg, _ := io.ReadAll(w.Body)
			t.Fatalf("%s: %d %s", path, w.StatusCode, msg)
		}
		if out != nil {
			if err := json.NewDecoder(w.Body).Decode(out); err != nil {
				t.Fatal(err)
			}
		}
	}
	owner := protocol.Login{Username: "admin", Password: rand.Text()}
	if err = CreateUser(db, owner, true); err != nil {
		t.Fatal(err)
	}
	var admin, user protocol.Session
	call(401, "", "GET", "/inventory", nil, nil)
	call(200, "", "POST", "/login", owner, &admin)
	a := admin.Token
	member := protocol.Login{Username: "member", Password: rand.Text()}
	call(200, a, "POST", "/users", member, nil)
	call(200, "", "POST", "/login", member, &user)
	u := user.Token
	call(403, u, "POST", "/groups", "private", nil)
	call(200, a, "POST", "/groups", "private", nil)
	call(200, a, "POST", "/groups", "lab", nil)
	grant := protocol.Grant{Username: "member", Group: "lab", Role: "operator"}
	call(200, a, "POST", "/access", grant, nil)
	call(403, u, "POST", "/invite", "private", nil)
	var code, token, retryCode, revokedCode string
	call(200, u, "POST", "/invite", "lab", &code)
	mac := protocol.Machine{
		Host: "test", OS: "darwin", Arch: "arm64", CPUs: 8, UID: "test-device",
		Username: "test-account", Memory: 16 << 30, Version: "dev",
	}
	call(200, code, "POST", "/enroll", mac, &token)
	call(401, code, "POST", "/enroll", mac, nil)
	call(200, a, "POST", "/invite", "private", &retryCode)
	call(409, retryCode, "POST", "/enroll", mac, nil)
	call(200, retryCode, "POST", "/enroll", protocol.Machine{Host: "other", OS: "linux", Arch: "amd64", CPUs: 4}, nil)
	call(200, token, "POST", "/heartbeat", nil, nil)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go h.Listener(listener)
	defer h.Shutdown()
	connect := func() *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.DefaultDialer.Dial("ws://"+listener.Addr().String()+"/presence", http.Header{"Authorization": {"Bearer " + token}})
		if err != nil {
			t.Fatal(err)
		}
		conn.SetReadDeadline(time.Now().Add(time.Second))
		if err := conn.WriteMessage(websocket.BinaryMessage, nil); err != nil {
			t.Fatal(err)
		}
		if _, _, err := conn.ReadMessage(); err != nil {
			t.Fatal(err)
		}
		return conn
	}
	live := connect()
	defer live.Close()
	level := 35
	report := protocol.Report{Processor: "M2", Interfaces: []protocol.Adapter{{Name: "en0"}}, Audio: protocol.AudioState{
		Enabled: true, Outputs: []protocol.Output{{ID: "speaker", Adjustable: true, Volume: &level}, {ID: "hdmi"}},
	}}
	var changes []protocol.AudioSetting
	call(401, u, "POST", "/report", report, nil)
	call(200, token, "POST", "/report", report, &changes)
	website := protocol.UserPreset{Kind: "website", Name: "Internal site", Payload: `"https://example.test/"`}
	call(200, a, "POST", "/presets", website, nil)
	var sites []protocol.UserPreset
	call(200, u, "GET", "/presets?kind=website", nil, &sites)
	if len(sites) != 0 {
		t.Fatal("website presets leaked to another account")
	}
	call(200, a, "GET", "/presets?kind=website", nil, &sites)
	if len(sites) != 1 || sites[0].Name != website.Name {
		t.Fatal("website preset was not saved")
	}
	website.Payload = `"file:///private.txt"`
	call(400, a, "POST", "/presets", website, nil)
	var snapshot protocol.Inventory
	call(200, u, "GET", "/inventory", nil, &snapshot)
	device := snapshot.Devices[0]
	if device.Report == nil || device.Report.Processor != "M2" || device.Report.Interfaces[0].Name != "en0" {
		t.Fatal("missing report")
	}
	for _, kind := range []string{protocol.PortForwardSession, protocol.VPNRoutesSession} {
		call(403, u, "POST", fmt.Sprintf("/devices/%d/sessions", device.ID), kind, nil)
	}
	var ticket protocol.SessionTicket
	call(200, a, "POST", fmt.Sprintf("/devices/%d/sessions", device.ID), "files", &ticket)
	var next protocol.SessionTicket
	call(200, token, "GET", "/sessions/next", nil, &next)
	if next.ID != ticket.ID {
		t.Fatal("session dispatch mismatch")
	}
	dialSession := func(path, token string) *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.DefaultDialer.Dial("ws://"+listener.Addr().String()+path, http.Header{"Authorization": {"Bearer " + token}, transport.ProtoHeader: {transport.ProtoValue}})
		if err != nil {
			t.Fatal(err)
		}
		conn.SetReadDeadline(time.Now().Add(time.Second))
		return conn
	}
	agentSession := dialSession("/agent/sessions/"+ticket.ID, token)
	adminSession := dialSession("/sessions/"+ticket.ID, a)
	defer agentSession.Close()
	defer adminSession.Close()
	adminSession.WriteJSON(protocol.FilesFrame{Op: "list", Path: "/test"})
	var request protocol.FilesFrame
	if err := agentSession.ReadJSON(&request); err != nil || request.Path != "/test" {
		t.Fatal("session relay failed", err)
	}
	agentSession.WriteJSON(protocol.FilesFrame{Done: true})
	var reply protocol.FilesFrame
	if err := adminSession.ReadJSON(&reply); err != nil || !reply.Done {
		t.Fatal("response relay failed", err)
	}
	// A fragmented binary transfer must survive both relay directions.
	wire, err := transport.EncodeFrame(transport.Frame{Type: transport.MsgFileChunk, Flags: transport.FlagBinary, Payload: bytes.Repeat([]byte{22, 44}, 128<<10)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]*websocket.Conn{{agentSession, adminSession}, {adminSession, agentSession}} {
		if err := pair[0].WriteMessage(websocket.BinaryMessage, wire); err != nil {
			t.Fatal(err)
		}
		kind, got, err := pair[1].ReadMessage()
		if err != nil || kind != websocket.BinaryMessage || !bytes.Equal(got, wire) {
			t.Fatal("binary relay", err)
		}
	}
	adminSession.Close()
	agentSession.Close()
	var auditCount int64
	if err := db.Table("audit").Where("session=? and action like 'file.%'", ticket.ID).Count(&auditCount).Error; err != nil || auditCount != 1 {
		t.Fatal("file request audit missing", err)
	}

	t.Run("browser session", func(t *testing.T) {
		origin := "http://" + listener.Addr().String()
		createURL := fmt.Sprintf("%s/web/devices/%d/sessions", origin, device.ID)
		create := func(want int, requestOrigin string) (protocol.SessionTicket, *http.Cookie) {
			t.Helper()
			req, err := http.NewRequest("POST", createURL, bytes.NewBufferString(`"files"`))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+a)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", requestOrigin)
			req.Header.Set("Sec-Fetch-Site", "same-origin")
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != want {
				t.Fatalf("create status %d, want %d", res.StatusCode, want)
			}
			if want != 200 {
				return protocol.SessionTicket{}, nil
			}
			var ticket protocol.SessionTicket
			if err := json.NewDecoder(res.Body).Decode(&ticket); err != nil {
				t.Fatal(err)
			}
			cookies := res.Cookies()
			if len(cookies) != 1 || cookies[0].Path != webSessionPath+ticket.ID ||
				!cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteStrictMode {
				t.Fatal("incorrect browser session cookie")
			}
			return ticket, cookies[0]
		}

		create(403, "https://other.example")
		ticket, cookie := create(200, origin)
		call(200, token, "GET", "/sessions/next", nil, &next)
		if next.ID != ticket.ID {
			t.Fatal("browser session was not dispatched")
		}
		agent := dialSession("/agent/sessions/"+ticket.ID, token)
		defer agent.Close()
		dial := *websocket.DefaultDialer
		dial.Subprotocols = []string{transport.ProtoValue}
		endpoint := "ws://" + listener.Addr().String() + webSessionPath + ticket.ID
		join := func(want int, origin string, sendCookie bool) *websocket.Conn {
			t.Helper()
			headers := http.Header{"Origin": {origin}}
			if sendCookie {
				headers.Set("Cookie", cookie.Name+"="+cookie.Value)
			}
			conn, res, err := dial.Dial(endpoint, headers)
			if res != nil && res.Body != nil {
				res.Body.Close()
			}
			if res == nil || res.StatusCode != want {
				t.Fatalf("browser join expected %d: %v", want, err)
			}
			return conn
		}
		join(403, "https://other.example", true)
		join(401, origin, false)
		browser := join(101, origin, true)
		defer browser.Close()
		if browser.Subprotocol() != transport.ProtoValue {
			t.Fatal("NDP2 subprotocol missing")
		}
		join(401, origin, true)
		if err := browser.WriteMessage(websocket.BinaryMessage, wire); err != nil {
			t.Fatal(err)
		}
		kind, got, err := agent.ReadMessage()
		if err != nil || kind != websocket.BinaryMessage || !bytes.Equal(got, wire) {
			t.Fatal("browser binary relay", err)
		}
	})

	t.Run("authorized port forwarding", func(t *testing.T) {
		var ticket protocol.SessionTicket
		call(200, a, "POST", fmt.Sprintf("/devices/%d/sessions", device.ID), protocol.PortForwardSession, &ticket)
		call(200, token, "GET", "/sessions/next", nil, &next)
		if next.ID != ticket.ID {
			t.Fatal("port forwarding session was not dispatched")
		}
		agent := dialSession("/agent/sessions/"+ticket.ID, token)
		defer agent.Close()
		operator := dialSession("/sessions/"+ticket.ID, a)
		defer operator.Close()
		if err := operator.WriteJSON(protocol.PortForwardFrame{Kind: "open", Port: 8080}); err != nil {
			t.Fatal(err)
		}
		var frame protocol.PortForwardFrame
		if err := agent.ReadJSON(&frame); err != nil || frame.Kind != "open" || frame.Port != 8080 {
			t.Fatalf("port request: %+v, %v", frame, err)
		}
		if err := agent.WriteJSON(protocol.PortForwardFrame{Kind: "ready"}); err != nil {
			t.Fatal(err)
		}
		if err := operator.ReadJSON(&frame); err != nil || frame.Kind != "ready" {
			t.Fatalf("port response: %+v, %v", frame, err)
		}
		var count int64
		if err := db.Table("audit").Where("session=? AND action=?", ticket.ID, "network.port_forward.open").Count(&count).Error; err != nil || count != 1 {
			t.Fatal("missing port forwarding audit entry", err)
		}
	})

	audioPath := fmt.Sprintf("/devices/%d/audio", device.ID)
	call(409, u, "POST", audioPath, protocol.AudioSetting{Output: "hdmi", Volume: &level}, nil)
	change := protocol.AudioSetting{Output: "speaker", Volume: &level}
	var revision uint64
	call(200, a, "GET", "/inventory/changes", nil, &revision)
	wait := func(token, path string) <-chan error {
		done := make(chan error, 1)
		go func() {
			req := httptest.NewRequest("GET", path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			res, err := h.Test(req, fiber.TestConfig{Timeout: 10 * time.Second, FailOnTimeout: true})
			if err == nil {
				defer res.Body.Close()
				if res.StatusCode != 200 {
					err = fmt.Errorf("%s returned %d", path, res.StatusCode)
				} else if path == "/audio/changes" {
					var pending bool
					if err = json.NewDecoder(res.Body).Decode(&pending); err == nil && !pending {
						err = fmt.Errorf("missed audio notification")
					}
				} else {
					var next uint64
					if err = json.NewDecoder(res.Body).Decode(&next); err == nil && next == revision {
						err = fmt.Errorf("missed inventory notification")
					}
				}
			}
			done <- err
		}()
		return done
	}
	audioReady := wait(token, "/audio/changes")
	inventoryReady := wait(a, fmt.Sprintf("/inventory/changes?since=%d", revision))
	time.Sleep(25 * time.Millisecond)
	start := time.Now()
	call(200, u, "POST", audioPath, change, nil)
	if err := <-audioReady; err != nil {
		t.Fatal(err)
	}
	call(200, token, "POST", "/report", report, &changes)
	if len(changes) != 1 || *changes[0].Volume != level {
		t.Fatal(changes)
	}
	level = 51
	call(200, token, "POST", "/report", report, &changes)
	if err := <-inventoryReady; err != nil {
		t.Fatal(err)
	}
	t.Logf("audio request through simulated agent and inventory notification: %v", time.Since(start))
	call(200, u, "POST", audioPath, change, nil)
	call(401, token, "GET", "/inventory", nil, nil)
	call(200, u, "POST", "/invite", "lab", &revokedCode)
	grant.Role = "viewer"
	call(200, a, "POST", "/access", grant, nil)
	call(403, u, "POST", audioPath, change, nil)
	call(403, u, "POST", fmt.Sprintf("/devices/%d/sessions", device.ID), "terminal", nil)
	call(200, token, "POST", "/report", report, &changes)
	if len(changes) != 0 {
		t.Fatal("revoked operator changed audio")
	}
	call(401, revokedCode, "POST", "/enroll", mac, nil)
	call(403, u, "POST", "/invite", "lab", nil)
	var inv protocol.Inventory
	call(200, u, "GET", "/inventory", nil, &inv)
	if len(inv.Accounts) != 0 || len(inv.Grants) != 0 {
		t.Fatal("viewer received account data")
	}
	var directory protocol.Inventory
	call(200, a, "GET", "/inventory", nil, &directory)
	if len(directory.Accounts) != 2 || !directory.Accounts[0].Admin || directory.Accounts[1].Username != member.Username ||
		len(directory.Grants) != 1 || directory.Grants[0] != grant {
		t.Fatal(directory)
	}
	if len(inv.Groups) != 1 || inv.Groups[0].Manage || len(inv.Devices) != 1 || inv.Devices[0].Machine != mac || !inv.Devices[0].Online {
		t.Fatal(inv)
	}
	replacement := connect()
	live.Close()
	call(200, a, "GET", "/inventory/changes", nil, &revision)
	var connected protocol.Inventory
	call(200, u, "GET", "/inventory", nil, &connected)
	if !connected.Devices[0].Online {
		t.Fatal("old connection closed replacement")
	}
	start = time.Now()
	replacement.Close()
	if err := <-wait(a, fmt.Sprintf("/inventory/changes?since=%d", revision)); err != nil {
		t.Fatal(err)
	}
	call(200, token, "POST", "/report", report, &changes)
	var offline protocol.Inventory
	call(200, u, "GET", "/inventory", nil, &offline)
	if offline.Devices[0].Online || offline.Devices[0].LastSeen == "" {
		t.Fatal("a recent report kept a disconnected device online")
	}
	t.Logf("socket close through offline inventory: %v", time.Since(start))
	call(409, a, "POST", audioPath, change, nil)
	grant.Role = "none"
	call(200, a, "POST", "/access", grant, nil)
	var empty protocol.Inventory
	call(200, u, "GET", "/inventory", nil, &empty)
	if len(empty.Groups)+len(empty.Devices) != 0 {
		t.Fatal(empty)
	}
	path := fmt.Sprintf("/devices/%d", inv.Devices[0].ID)
	call(403, u, "DELETE", path, nil, nil)
	call(200, a, "GET", "/inventory", nil, &inv)
	if len(inv.Groups) != 2 || !inv.Groups[0].Manage || len(inv.Devices) != 2 {
		t.Fatal(inv)
	}
	call(200, a, "DELETE", path, nil, nil)
	call(401, token, "POST", "/heartbeat", nil, nil)
	call(200, u, "POST", "/logout", nil, nil)
	call(401, u, "GET", "/inventory", nil, nil)
	secret, err := (server{db: db}).groupSecret("private")
	if err != nil {
		t.Fatal(err)
	}
	var first, second string
	call(200, secret, "POST", "/deploy", protocol.Machine{Host: "deployment-one", OS: "linux", Arch: "amd64", CPUs: 4, UID: "deployment-one"}, &first)
	call(200, secret, "POST", "/deploy", protocol.Machine{Host: "deployment-two", OS: "windows", Arch: "amd64", CPUs: 4, UID: "deployment-two"}, &second)
	var rotated string
	call(200, secret, "POST", "/deploy", protocol.Machine{Host: "deployment-one", OS: "linux", Arch: "amd64", CPUs: 4, UID: "deployment-one"}, &rotated)
	call(401, first, "POST", "/heartbeat", nil, nil)
	first = rotated
	call(200, first, "POST", "/agent/machine", protocol.Machine{Host: "renamed", OS: "linux", Arch: "amd64", CPUs: 8, Version: "2"}, nil)
	call(200, a, "GET", "/inventory", nil, &inv)
	found := false
	for _, d := range inv.Devices {
		if d.UID == "deployment-one" {
			found = d.Host == "renamed" && d.Version == "2"
		}
	}
	if !found || first == second {
		t.Fatal("group deployment identity was not preserved")
	}
	call(204, second, "POST", "/agent/decommission", nil, nil)
	call(401, second, "POST", "/heartbeat", nil, nil)
	call(401, second, "POST", "/agent/decommission", nil, nil)
}
