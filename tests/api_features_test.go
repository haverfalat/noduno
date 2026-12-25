package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/gofiber/fiber/v3"

	"noduno/internal/agent/files"
	"noduno/internal/api"
	"noduno/pkg/client"
	"noduno/pkg/core/operations"
	"noduno/pkg/protocol"
)

func TestAPIWithPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is unset")
	}
	t.Setenv("NODUNO_AUTO_SYNC", "false")
	t.Setenv("NODUNO_DISABLE_DIRECT", "1")
	setup, err := api.Open(dsn)
	if err != nil {
		t.Fatal("could not connect to test database")
	}
	setupPool, err := setup.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = setupPool.Close() })
	schema := fmt.Sprintf("noduno_test_%d", time.Now().UnixNano())
	if err := setup.Exec("create schema " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := setup.Exec("drop schema " + schema + " cascade").Error; err != nil {
			t.Error(err)
		}
	})
	scopedDSN := dsn + " search_path=" + schema
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		dbURL, err := url.Parse(dsn)
		if err != nil {
			t.Fatal("invalid test database configuration")
		}
		params := dbURL.Query()
		params.Set("search_path", schema)
		dbURL.RawQuery = params.Encode()
		scopedDSN = dbURL.String()
	}
	db, err := api.Open(scopedDSN)
	if err != nil {
		t.Fatal("could not connect to test schema")
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	if err := db.Exec(api.Schema).Error; err != nil {
		t.Fatal(err)
	}
	admin := protocol.Login{Username: "test-admin", Password: "only-for-local-tests"}
	if err := api.CreateUser(db, admin, true); err != nil {
		t.Fatal(err)
	}
	viewer := protocol.Login{Username: "test-viewer", Password: "only-for-local-tests"}
	if err := api.CreateUser(db, viewer, false); err != nil {
		t.Fatal(err)
	}

	web := t.TempDir()
	const page = "<!doctype html><title>Noduno</title>"
	if err := os.WriteFile(filepath.Join(web, "index.html"), []byte(page), 0600); err != nil {
		t.Fatal(err)
	}
	app := api.NewWithWebAdmin(db, web)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := "http://" + listener.Addr().String()
	serverErr := make(chan error, 1)
	go func() { serverErr <- app.Listener(listener, fiber.ListenConfig{DisableStartupMessage: true}) }()
	t.Cleanup(func() {
		if err := app.ShutdownWithTimeout(5 * time.Second); err != nil {
			t.Error(err)
		}
		if err := <-serverErr; err != nil {
			t.Error(err)
		}
	})
	httpClient := &http.Client{Timeout: 15 * time.Second}
	request := func(method, path, token string, payload any, status int, out any) []byte {
		t.Helper()
		var data []byte
		if payload != nil {
			var err error
			data, err = json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
		}
		req, err := http.NewRequest(method, server+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := httpClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != status {
			t.Fatalf("%s %s returned %d, want %d", method, path, res.StatusCode, status)
		}
		if out != nil {
			if err := json.Unmarshal(body, out); err != nil {
				t.Fatalf("%s %s: %v", method, path, err)
			}
		}
		return body
	}

	if got := request("GET", "/web/", "", nil, http.StatusOK, nil); string(got) != page {
		t.Fatal("web admin did not serve its index")
	}
	var login protocol.Session
	request("POST", "/login", "", admin, http.StatusOK, &login)
	request("GET", "/inventory", "", nil, http.StatusUnauthorized, nil)
	request("POST", "/groups", login.Token, "test-group", http.StatusOK, nil)
	var invite, agentToken string
	request("POST", "/invite", login.Token, "test-group", http.StatusOK, &invite)
	machine := protocol.Machine{Host: "test-device", UID: "test-uid", OS: "windows", Arch: "amd64", CPUs: 4}
	request("POST", "/enroll", invite, machine, http.StatusOK, &agentToken)
	request("POST", "/heartbeat", agentToken, nil, http.StatusOK, nil)
	request("POST", "/report", agentToken, protocol.Report{
		Model: "test-model", Metrics: &protocol.LiveMetrics{CPUPct: 12},
	}, http.StatusOK, nil)
	var inventory protocol.Inventory
	request("GET", "/inventory", login.Token, nil, http.StatusOK, &inventory)
	if len(inventory.Devices) != 1 || inventory.Devices[0].Host != machine.Host {
		t.Fatalf("inventory did not contain the enrolled device")
	}
	if report := inventory.Devices[0].Report; report == nil || report.Model != "test-model" {
		t.Fatal("inventory did not contain the submitted device report")
	}
	device := fmt.Sprintf("/devices/%d", inventory.Devices[0].ID)
	request("POST", "/access", login.Token, protocol.Grant{
		Username: viewer.Username, Group: "test-group", Role: "viewer",
	}, http.StatusOK, nil)
	var viewerLogin protocol.Session
	request("POST", "/login", "", viewer, http.StatusOK, &viewerLogin)
	var viewerInventory protocol.Inventory
	request("GET", "/inventory", viewerLogin.Token, nil, http.StatusOK, &viewerInventory)
	if len(viewerInventory.Devices) != 1 || viewerInventory.Devices[0].Manage {
		t.Fatal("viewer could not access the device with read-only permissions")
	}

	var portRule protocol.PortForwardRule
	request("POST", device+"/port-forwards", login.Token, protocol.PortForwardRule{
		Name: "test-forward", RemoteHost: "127.0.0.1", RemotePort: 8080, Active: true, ActivatedForAdmin: true,
	}, http.StatusOK, &portRule)
	var portRules []protocol.PortForwardRule
	request("GET", device+"/port-forwards", login.Token, nil, http.StatusOK, &portRules)
	if len(portRules) != 1 || portRules[0].ID != portRule.ID {
		t.Fatal("port forward rule was not listed")
	}
	request("DELETE", fmt.Sprintf("%s/port-forwards/%d", device, portRule.ID), login.Token, nil, http.StatusNoContent, nil)

	var vpnRule protocol.VPNRouteRule
	request("POST", device+"/vpn-routes", login.Token, protocol.VPNRouteRule{
		Name: "test-subnet", CIDR: "192.0.2.0/24", Active: true, ActivatedForAdmin: true,
	}, http.StatusOK, &vpnRule)
	var vpnRules []protocol.VPNRouteRule
	request("GET", device+"/vpn-routes", login.Token, nil, http.StatusOK, &vpnRules)
	if len(vpnRules) != 1 || vpnRules[0].ID != vpnRule.ID {
		t.Fatal("VPN route rule was not listed")
	}
	request("DELETE", fmt.Sprintf("%s/vpn-routes/%d", device, vpnRule.ID), login.Token, nil, http.StatusNoContent, nil)

	for _, format := range []string{"csv", "json", "jsonl", "txt", "xlsx", "pdf", "zip"} {
		out := request("POST", "/export", login.Token, protocol.ExportRequest{Source: "devices", Format: format}, http.StatusOK, nil)
		if len(out) == 0 {
			t.Fatalf("%s export was empty", format)
		}
	}
	var audit []protocol.AuditEvent
	request("GET", "/audit", login.Token, nil, http.StatusOK, &audit)
	loginAudited := false
	for _, entry := range audit {
		if entry.Action == "auth.login" {
			loginAudited = true
		}
		for _, secret := range []string{invite, agentToken, login.Token, admin.Password} {
			if secret != "" && strings.Contains(entry.Metadata, secret) {
				t.Fatal("audit metadata contained a credential")
			}
		}
	}
	if !loginAudited {
		t.Fatal("login did not generate an audit record")
	}

	job := protocol.ScheduledJob{
		Name: "test inventory", ActionID: "sys.info", ScheduleType: "daily", ScheduleExpr: "12:00", Timezone: "UTC",
		Params: "[]",
	}
	request("POST", "/schedules", login.Token, job, http.StatusBadRequest, nil)
	job.Params = "{}"
	request("POST", "/schedules", login.Token, job, http.StatusOK, &job)
	jobPath := fmt.Sprintf("/schedules/%d", job.ID)
	request("POST", jobPath+"/pause", login.Token, nil, http.StatusNoContent, nil)
	request("POST", jobPath+"/resume", login.Token, nil, http.StatusNoContent, nil)
	request("POST", jobPath+"/run-now", login.Token, nil, http.StatusAccepted, nil)
	deadline := time.Now().Add(3 * time.Second)
	for {
		var runs []protocol.ScheduledRun
		request("GET", "/schedules/runs", login.Token, nil, http.StatusOK, &runs)
		if len(runs) > 0 && runs[0].FinishedAt != "" {
			if runs[0].Status != string(operations.StateFailed) {
				t.Fatalf("undispatched job was recorded as %q", runs[0].Status)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scheduled run did not finish")
		}
		time.Sleep(20 * time.Millisecond)
	}
	request("DELETE", jobPath, login.Token, nil, http.StatusNoContent, nil)
	testFileRelay(t, server, login.Token, agentToken, inventory.Devices[0].ID)
	request("POST", "/logout", login.Token, nil, http.StatusOK, nil)
	request("GET", "/inventory", login.Token, nil, http.StatusUnauthorized, nil)
}

func testFileRelay(t *testing.T, server, adminToken, agentToken string, deviceID int64) {
	t.Helper()
	presence, response, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(server, "http")+"/presence",
		http.Header{"Authorization": {"Bearer " + agentToken}},
	)
	if response != nil {
		_ = response.Body.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	defer presence.Close()
	if err := presence.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := presence.WriteMessage(websocket.BinaryMessage, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := presence.ReadMessage(); err != nil {
		t.Fatal(err)
	}

	admin := client.Client{Server: server, Token: adminToken}
	agent := client.Client{Server: server, Token: agentToken}
	transfer := func(run func(*client.Stream) error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		agentResult := make(chan error, 1)
		go func() {
			var ticket protocol.SessionTicket
			if err := agent.DoContext(ctx, "GET", "/sessions/next", nil, &ticket); err != nil {
				agentResult <- err
				return
			}
			conn, err := agent.Stream("/agent/sessions/" + ticket.ID)
			if err != nil {
				agentResult <- err
				return
			}
			files.Serve(conn)
			agentResult <- conn.Close()
		}()
		conn, err := admin.OpenSession(deviceID, "files")
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if err := conn.SetReadDeadline(time.Now().Add(8 * time.Second)); err != nil {
			t.Fatal(err)
		}
		if err := run(conn); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
			t.Fatal("agent file session did not finish")
		case err := <-agentResult:
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	payload := bytes.Repeat([]byte("Noduno file relay smoke test\n"), 100000)
	path := filepath.Join(t.TempDir(), "relay-test.txt")
	transfer(func(conn *client.Stream) error {
		_, err := conn.UploadFile(bytes.NewReader(payload), protocol.FilesFrame{
			Op: "upload", Path: path, Transfer: "3d55be46e9cf4aa0aaed45319f0777db", Total: int64(len(payload)),
		}, nil)
		return err
	})
	var downloaded bytes.Buffer
	transfer(func(conn *client.Stream) error {
		_, err := conn.DownloadTo(&downloaded, protocol.FilesFrame{Op: "download", Path: path}, int64(len(payload)), nil)
		return err
	})
	if !bytes.Equal(downloaded.Bytes(), payload) {
		t.Fatal("downloaded file differs from uploaded file")
	}
}
