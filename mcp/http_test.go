package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const clientSecret = "client-geheimnis-0123456789-abcdefghij"

func secretFile(t *testing.T, content string, mode os.FileMode) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "s")
	if err := os.WriteFile(f, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(f, mode)
	return f
}

// T4/T5/T13: aus per Voreinstellung; ohne TLS nur der eigene Rechner; eigenes Geheimnis, nie das OMP-Token.
func TestHTTPConfig(t *testing.T) {
	good := secretFile(t, clientSecret, 0o600)
	for name, tc := range map[string]struct {
		env map[string]string
		on  bool
		ok  bool
	}{
		"aus":               {map[string]string{}, false, true},
		"lokal":             {map[string]string{"OMP_MCP_HTTP_LISTEN": "127.0.0.1:8095", "OMP_MCP_HTTP_CLIENT_TOKEN_FILE": good}, true, true},
		"Netz ohne TLS":     {map[string]string{"OMP_MCP_HTTP_LISTEN": "0.0.0.0:8095", "OMP_MCP_HTTP_CLIENT_TOKEN_FILE": good}, false, false},
		"alle ohne TLS":     {map[string]string{"OMP_MCP_HTTP_LISTEN": ":8095", "OMP_MCP_HTTP_CLIENT_TOKEN_FILE": good}, false, false},
		"Netz mit TLS":      {map[string]string{"OMP_MCP_HTTP_LISTEN": "0.0.0.0:8095", "OMP_MCP_HTTP_CLIENT_TOKEN_FILE": good, "OMP_MCP_HTTP_TLS_CERT": "c", "OMP_MCP_HTTP_TLS_KEY": "k"}, true, true},
		"ohne Geheimnis":    {map[string]string{"OMP_MCP_HTTP_LISTEN": "127.0.0.1:8095"}, false, false},
		"Datei lesbar":      {map[string]string{"OMP_MCP_HTTP_LISTEN": "127.0.0.1:8095", "OMP_MCP_HTTP_CLIENT_TOKEN_FILE": secretFile(t, clientSecret, 0o640)}, false, false},
		"zu kurz":           {map[string]string{"OMP_MCP_HTTP_LISTEN": "127.0.0.1:8095", "OMP_MCP_HTTP_CLIENT_TOKEN_FILE": secretFile(t, "kurz", 0o600)}, false, false},
		"OMP-Token genutzt": {map[string]string{"OMP_MCP_HTTP_LISTEN": "127.0.0.1:8095", "OMP_MCP_HTTP_CLIENT_TOKEN_FILE": secretFile(t, testToken+strings.Repeat("x", 30), 0o600)}, false, false},
	} {
		h, err := loadHTTPConfig(func(k string) string { return tc.env[k] }, testToken)
		if (err == nil) != tc.ok || (h != nil) != tc.on {
			t.Errorf("%s: %v %v", name, h != nil, err)
		}
	}
}

// Herkunft, Anmeldung, Methoden, Kopf/Körper-Abgleich; das Client-Geheimnis erreicht OMP nie.
func TestHTTPTransport(t *testing.T) {
	var seen []string
	omp := fakeOMP(t, "Mischer", &seen)
	env := map[string]string{"OMP_MCP_URL": omp.URL, "OMP_MCP_TOKEN": testToken, "OMP_MCP_HTTP_LISTEN": "127.0.0.1:0",
		"OMP_MCP_HTTP_CLIENT_TOKEN_FILE": secretFile(t, clientSecret, 0o600), "OMP_MCP_HTTP_ORIGINS": "http://erlaubt.example"}
	get := func(k string) string { return env[k] }
	c, err := loadConfig(get)
	if err != nil {
		t.Fatal(err)
	}
	h, err := loadHTTPConfig(get, c.token)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h.handler(newServer(c)))
	defer srv.Close()

	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"omp_list_nodes","arguments":{},"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"t","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`
	do := func(method, body string, hdr map[string]string) (int, string) {
		req, _ := http.NewRequest(method, srv.URL+httpPath, strings.NewReader(body))
		for k, v := range map[string]string{"Authorization": "Bearer " + clientSecret, "Content-Type": "application/json", "Accept": "application/json, text/event-stream",
			"Mcp-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/call", "Mcp-Name": "omp_list_nodes"} {
			req.Header.Set(k, v)
		}
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}

	if code, body := do(http.MethodPost, call, nil); code != 200 || !strings.Contains(body, "untrusted") {
		t.Fatalf("tools/call = %d %s", code, body)
	}
	if len(seen) != 1 || seen[0] != "GET /api/v1/nodes Bearer "+testToken {
		t.Fatalf("an OMP: %v", seen)
	}
	for name, tc := range map[string]struct {
		method string
		hdr    map[string]string
		want   int
	}{
		"fremde Herkunft":      {http.MethodPost, map[string]string{"Origin": "http://evil.example"}, 403},
		"Herkunft null":        {http.MethodPost, map[string]string{"Origin": "null"}, 403},
		"ohne Geheimnis":       {http.MethodPost, map[string]string{"Authorization": ""}, 401},
		"OMP-Token als Client": {http.MethodPost, map[string]string{"Authorization": "Bearer " + testToken}, 401},
		"GET":                  {http.MethodGet, nil, 405},
		"DELETE":               {http.MethodDelete, nil, 405},
		"Kopf widerspricht":    {http.MethodPost, map[string]string{"Mcp-Method": "tools/list"}, 400},
		"Name widerspricht":    {http.MethodPost, map[string]string{"Mcp-Name": "omp_get_graph"}, 400},
	} {
		if code, body := do(tc.method, call, tc.hdr); code != tc.want {
			t.Errorf("%s = %d %s, want %d", name, code, body, tc.want)
		}
	}
	if code, _ := do(http.MethodPost, call, map[string]string{"Origin": "http://erlaubt.example"}); code != 200 {
		t.Errorf("erlaubte Herkunft = %d", code)
	}
	if len(seen) != 2 {
		t.Errorf("abgewiesene Anfragen haben OMP erreicht: %v", seen)
	}
}
