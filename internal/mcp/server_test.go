package mcp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"pos-hid-sim/internal/hid"
	"pos-hid-sim/internal/usbip"
	"pos-hid-sim/internal/winattach"
	"testing"
)

func TestMCPInitializeToolsAndListReaders(t *testing.T) {
	uSrv := usbip.NewServer("127.0.0.1:0", hid.DefaultProfiles(4, hid.ModeComposite))
	mSrv := NewServer(uSrv, winattach.NewManager("127.0.0.1", 3240))
	ts := httptest.NewServer(mSrv.Handler())
	defer ts.Close()

	// initialize
	resp := postRPC(t, ts.URL+"/mcp", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	if resp.Error != nil {
		t.Fatalf("erro em initialize: %+v", resp.Error)
	}

	// tools/list
	resp = postRPC(t, ts.URL+"/mcp", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if resp.Error != nil {
		t.Fatalf("erro em tools/list: %+v", resp.Error)
	}
	var toolsWrap struct {
		Tools []map[string]any `json:"tools"`
	}
	if err := json.Unmarshal(resp.Result, &toolsWrap); err != nil {
		t.Fatal(err)
	}
	if len(toolsWrap.Tools) != 9 {
		t.Fatalf("esperado 9 tools MCP, obtido %d", len(toolsWrap.Tools))
	}

	// tools/call -> list_readers
	resp = postRPC(t, ts.URL+"/mcp", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_readers","arguments":{}}}`)
	if resp.Error != nil {
		t.Fatalf("erro em list_readers: %+v", resp.Error)
	}
	if !bytes.Contains(resp.Result, []byte("reader-4")) {
		t.Fatalf("resposta list_readers não contém reader-4: %s", string(resp.Result))
	}

	// tools/call -> send_simultaneous_scans (leitores não anexados retornam erro por item, sem quebrar o RPC)
	resp = postRPC(t, ts.URL+"/mcp", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"send_simultaneous_scans","arguments":{"scans":[{"reader_id":"reader-1","code":"123"},{"reader_id":"reader-2","code":"456"}]}}}`)
	if resp.Error != nil {
		t.Fatalf("erro RPC em send_simultaneous_scans: %+v", resp.Error)
	}
	if !bytes.Contains(resp.Result, []byte("não está anexado")) {
		t.Fatalf("esperava aviso de não anexado: %s", string(resp.Result))
	}
}

type rawRPCResp struct {
	JSONRPC string          `json:"jsonrpc"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

func postRPC(t *testing.T, url, body string) rawRPCResp {
	t.Helper()
	res, err := http.Post(url, "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out rawRPCResp
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}
