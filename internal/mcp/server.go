package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"pos-hid-sim/internal/hid"
	"pos-hid-sim/internal/usbip"
	"pos-hid-sim/internal/winattach"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	serverName    = "pos-hid-sim"
	serverVersion = "1.0.0"
	protocolVer   = "2025-03-26"
)

// Server expõe simultaneamente MCP Streamable HTTP (POST /mcp) e API REST (/api/*).
type Server struct {
	usbipServer *usbip.Server
	driverMgr   winattach.Manager
	mux         *http.ServeMux
}

// NewServer cria o handler HTTP unificado (MCP + REST).
func NewServer(usbipServer *usbip.Server, driverMgr winattach.Manager) *Server {
	s := &Server{
		usbipServer: usbipServer,
		driverMgr:   driverMgr,
		mux:         http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

// Handler retorna o http.Handler principal.
func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("POST /mcp", s.handleMCP)
	s.mux.HandleFunc("GET /mcp", s.handleMCPGet)

	s.mux.HandleFunc("GET /api/readers", s.handleListReaders)
	s.mux.HandleFunc("POST /api/readers", s.handleCreateReader)
	s.mux.HandleFunc("DELETE /api/readers/{id}", s.handleDeleteReader)
	s.mux.HandleFunc("POST /api/attach", s.handleAttach)
	s.mux.HandleFunc("POST /api/detach", s.handleDetach)
	s.mux.HandleFunc("POST /api/scan", s.handleScan)
	s.mux.HandleFunc("POST /api/scan/simultaneous", s.handleScanSimultaneous)
	s.mux.HandleFunc("GET /api/driver-status", s.handleDriverStatus)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	readers := s.usbipServer.List()
	attached := 0
	for _, r := range readers {
		if r.Attached {
			attached++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":           "ok",
		"service":          serverName,
		"version":          serverVersion,
		"readers_total":    len(readers),
		"readers_attached": attached,
		"mcp_endpoint":     "/mcp",
	})
}

func (s *Server) handleMCPGet(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"name":             serverName,
		"version":          serverVersion,
		"protocolVersion":  protocolVer,
		"transport":        "streamable-http",
		"instructions":     "Use POST /mcp com JSON-RPC 2.0 (initialize, tools/list, tools/call).",
	})
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	var req rpcRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32700, Message: "JSON inválido: " + err.Error()},
		})
		return
	}

	switch req.Method {
	case "initialize":
		writeJSON(w, http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": protocolVer,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]any{
					"name":    serverName,
					"version": serverVersion,
				},
			},
		})
	case "notifications/initialized", "notifications/cancelled":
		w.WriteHeader(http.StatusAccepted)
	case "ping":
		writeJSON(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}})
	case "tools/list":
		writeJSON(w, http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": toolDefinitions()},
		})
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			writeJSON(w, http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "Parâmetros inválidos: " + err.Error()},
			})
			return
		}
		out, err := s.callTool(r.Context(), p.Name, p.Arguments)
		if err != nil {
			writeJSON(w, http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: map[string]any{
					"isError": true,
					"content": []map[string]any{{"type": "text", "text": err.Error()}},
				},
			})
			return
		}
		raw, _ := json.MarshalIndent(out, "", "  ")
		writeJSON(w, http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{{"type": "text", "text": string(raw)}},
			},
		})
	default:
		writeJSON(w, http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("método MCP não suportado: %s", req.Method)},
		})
	}
}

func toolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name":        "list_readers",
			"description": "Lista todos os leitores virtuais USB POS/HID configurados, seus BusIDs, VID/PID, status de anexação e contagem de bipes.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name":        "create_reader",
			"description": "Cria um novo leitor virtual USB (Composite HID Keyboard + POS Barcode Scanner, somente Keyboard ou somente POS) e opcionalmente anexa no Windows.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":          map[string]any{"type": "string", "description": "Identificador único (ex.: reader-5)."},
					"name":        map[string]any{"type": "string", "description": "Nome amigável do leitor."},
					"brand":       map[string]any{"type": "string", "enum": []string{"honeywell", "zebra", "datalogic", "newland", "generic"}},
					"vendor_id":   map[string]any{"type": "string", "description": "VID em hexadecimal opcional (ex.: 0x0C2E)."},
					"product_id":  map[string]any{"type": "string", "description": "PID em hexadecimal opcional (ex.: 0x0B65)."},
					"serial":      map[string]any{"type": "string", "description": "Número de série USB opcional."},
					"mode":        map[string]any{"type": "string", "enum": []string{"composite", "keyboard", "pos"}, "default": "composite"},
					"auto_attach": map[string]any{"type": "boolean", "default": true},
				},
			},
		},
		{
			"name":        "remove_reader",
			"description": "Desanexa (no Windows) e remove um leitor virtual pelo reader_id.",
			"inputSchema": map[string]any{
				"type":       "object",
				"required":   []string{"reader_id"},
				"properties": map[string]any{"reader_id": map[string]any{"type": "string"}},
			},
		},
		{
			"name":        "attach_readers",
			"description": "Anexa um leitor específico ou todos os leitores virtuais no Gerenciador de Dispositivos do Windows via usbip-win2.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"reader_id": map[string]any{"type": "string", "description": "Opcional; vazio = anexar todos."}},
			},
		},
		{
			"name":        "detach_readers",
			"description": "Desanexa um leitor específico ou todos os leitores virtuais do Windows.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"reader_id": map[string]any{"type": "string", "description": "Opcional; vazio = desanexar todos."}},
			},
		},
		{
			"name":        "send_scan",
			"description": "Envia um código de barras por um leitor virtual específico (via HID Keyboard e/ou POS HID Barcode Scanner).",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"reader_id", "code"},
				"properties": map[string]any{
					"reader_id":     map[string]any{"type": "string"},
					"code":          map[string]any{"type": "string"},
					"char_delay_ms": map[string]any{"type": "integer", "default": 2},
					"press_enter":   map[string]any{"type": "boolean", "default": true},
				},
			},
		},
		{
			"name":        "send_simultaneous_scans",
			"description": "Dispara códigos de barras simultaneamente em múltiplos leitores virtuais (barreira de largada) para testar isolamento multi-leitor e sobreposição.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"scans"},
				"properties": map[string]any{
					"scans": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type":     "object",
							"required": []string{"reader_id", "code"},
							"properties": map[string]any{
								"reader_id": map[string]any{"type": "string"},
								"code":      map[string]any{"type": "string"},
							},
						},
					},
					"char_delay_ms": map[string]any{"type": "integer", "default": 2},
					"stagger_ms":    map[string]any{"type": "integer", "default": 0},
					"press_enter":   map[string]any{"type": "boolean", "default": true},
				},
			},
		},
		{
			"name":        "run_stress_test",
			"description": "Executa um teste de carga paralelo enviando vários códigos por leitor.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"reader_ids":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"count_per_reader": map[string]any{"type": "integer", "default": 5},
					"interval_ms":      map[string]any{"type": "integer", "default": 150},
					"prefix":           map[string]any{"type": "string", "default": "78959217"},
					"char_delay_ms":    map[string]any{"type": "integer", "default": 2},
				},
			},
		},
		{
			"name":        "driver_status",
			"description": "Verifica status do driver usbip-win2, driver nativo hidscanner.inf e os dispositivos POS/HID ativos no Gerenciador de Dispositivos do Windows.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
	}
}

type createReaderArgs struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Brand      string          `json:"brand"`
	VendorID   string          `json:"vendor_id"`
	ProductID  string          `json:"product_id"`
	Serial     string          `json:"serial"`
	Mode       hid.ScannerMode `json:"mode"`
	AutoAttach *bool           `json:"auto_attach"`
}

type sendScanArgs struct {
	ReaderID    string `json:"reader_id"`
	Code        string `json:"code"`
	CharDelayMs *int   `json:"char_delay_ms"`
	PressEnter  *bool  `json:"press_enter"`
}

type simultaneousArgs struct {
	Scans       []usbip.SimultaneousItem `json:"scans"`
	CharDelayMs *int                     `json:"char_delay_ms"`
	StaggerMs   int                      `json:"stagger_ms"`
	PressEnter  *bool                    `json:"press_enter"`
}

type stressArgs struct {
	ReaderIDs      []string `json:"reader_ids"`
	CountPerReader int      `json:"count_per_reader"`
	IntervalMs     int      `json:"interval_ms"`
	Prefix         string   `json:"prefix"`
	CharDelayMs    *int     `json:"char_delay_ms"`
}

func (s *Server) callTool(ctx context.Context, name string, rawArgs json.RawMessage) (any, error) {
	switch name {
	case "list_readers":
		return map[string]any{"readers": s.usbipServer.List()}, nil
	case "create_reader":
		var a createReaderArgs
		if len(rawArgs) > 0 {
			if err := json.Unmarshal(rawArgs, &a); err != nil {
				return nil, err
			}
		}
		return s.doCreateReader(a)
	case "remove_reader":
		var a struct {
			ReaderID string `json:"reader_id"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, err
		}
		return s.doRemoveReader(a.ReaderID)
	case "attach_readers":
		var a struct {
			ReaderID string `json:"reader_id"`
		}
		if len(rawArgs) > 0 {
			_ = json.Unmarshal(rawArgs, &a)
		}
		return s.doAttach(a.ReaderID), nil
	case "detach_readers":
		var a struct {
			ReaderID string `json:"reader_id"`
		}
		if len(rawArgs) > 0 {
			_ = json.Unmarshal(rawArgs, &a)
		}
		return s.doDetach(a.ReaderID), nil
	case "send_scan":
		var a sendScanArgs
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, err
		}
		charDelay := 2
		if a.CharDelayMs != nil {
			charDelay = *a.CharDelayMs
		}
		pressEnter := true
		if a.PressEnter != nil {
			pressEnter = *a.PressEnter
		}
		return s.usbipServer.SendScan(ctx, a.ReaderID, a.Code, charDelay, pressEnter), nil
	case "send_simultaneous_scans":
		var a simultaneousArgs
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, err
		}
		charDelay := 2
		if a.CharDelayMs != nil {
			charDelay = *a.CharDelayMs
		}
		pressEnter := true
		if a.PressEnter != nil {
			pressEnter = *a.PressEnter
		}
		results := s.usbipServer.SendSimultaneous(ctx, a.Scans, charDelay, a.StaggerMs, pressEnter)
		return map[string]any{"results": results}, nil
	case "run_stress_test":
		var a stressArgs
		if len(rawArgs) > 0 {
			if err := json.Unmarshal(rawArgs, &a); err != nil {
				return nil, err
			}
		}
		return s.doStressTest(ctx, a), nil
	case "driver_status":
		return s.driverMgr.DriverStatus(), nil
	default:
		return nil, fmt.Errorf("tool MCP desconhecido: %s", name)
	}
}

func (s *Server) doCreateReader(a createReaderArgs) (any, error) {
	brandKey := strings.ToLower(strings.TrimSpace(a.Brand))
	if brandKey == "" {
		brandKey = "generic"
	}
	preset, ok := hid.BrandPresets[brandKey]
	if !ok {
		preset = hid.BrandPresets["generic"]
	}

	vid := preset.VendorID
	if v, ok := parseHexUint16(a.VendorID); ok {
		vid = v
	}
	pid := preset.ProductID
	if v, ok := parseHexUint16(a.ProductID); ok {
		pid = v
	}
	if a.Mode == "" {
		a.Mode = hid.ModeComposite
	}

	snap, err := s.usbipServer.AddReader(hid.ScannerProfile{
		ID:           a.ID,
		Name:         a.Name,
		Manufacturer: preset.Manufacturer,
		Product:      preset.Product,
		Serial:       a.Serial,
		VendorID:     vid,
		ProductID:    pid,
		Mode:         hid.NormalizeMode(a.Mode),
	})
	if err != nil {
		return nil, err
	}

	autoAttach := true
	if a.AutoAttach != nil {
		autoAttach = *a.AutoAttach
	}
	var attachRes *winattach.AttachResult
	if autoAttach {
		res := s.driverMgr.Attach(snap.BusID)
		attachRes = &res
	}
	return map[string]any{"reader": snap, "attach": attachRes}, nil
}

func (s *Server) doRemoveReader(id string) (any, error) {
	snap, exists := s.usbipServer.Get(id)
	if !exists {
		return nil, fmt.Errorf("leitor %q não encontrado", id)
	}
	detachRes := s.driverMgr.DetachByBusID(snap.BusID)
	_, err := s.usbipServer.RemoveReader(id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"removed": id, "detach": detachRes}, nil
}

func (s *Server) doAttach(readerID string) any {
	if strings.TrimSpace(readerID) != "" {
		snap, ok := s.usbipServer.Get(readerID)
		if !ok {
			return map[string]any{"error": fmt.Sprintf("leitor %q não encontrado", readerID)}
		}
		return map[string]any{"results": []winattach.AttachResult{s.driverMgr.Attach(snap.BusID)}}
	}
	readers := s.usbipServer.List()
	busIDs := make([]string, 0, len(readers))
	for _, r := range readers {
		busIDs = append(busIDs, r.BusID)
	}
	return map[string]any{"results": s.driverMgr.AttachAll(busIDs)}
}

func (s *Server) doDetach(readerID string) any {
	if strings.TrimSpace(readerID) != "" {
		snap, ok := s.usbipServer.Get(readerID)
		if !ok {
			return map[string]any{"error": fmt.Sprintf("leitor %q não encontrado", readerID)}
		}
		return map[string]any{"results": []winattach.AttachResult{s.driverMgr.DetachByBusID(snap.BusID)}}
	}
	return map[string]any{"results": s.driverMgr.DetachAll()}
}

func (s *Server) doStressTest(ctx context.Context, a stressArgs) map[string]any {
	ids := a.ReaderIDs
	if len(ids) == 0 {
		for _, r := range s.usbipServer.List() {
			ids = append(ids, r.ID)
		}
	}
	count := a.CountPerReader
	if count <= 0 {
		count = 5
	}
	interval := a.IntervalMs
	if interval < 0 {
		interval = 0
	}
	prefix := a.Prefix
	if prefix == "" {
		prefix = "78959217"
	}
	charDelay := 2
	if a.CharDelayMs != nil {
		charDelay = *a.CharDelayMs
	}

	var mu sync.Mutex
	var allResults []usbip.ScanResult
	var wg sync.WaitGroup
	start := time.Now()

	for rIdx, id := range ids {
		wg.Add(1)
		go func(readerIndex int, readerID string) {
			defer wg.Done()
			for n := 1; n <= count; n++ {
				if ctx.Err() != nil {
					return
				}
				code := fmt.Sprintf("%s%d%04d", prefix, readerIndex+1, n)
				res := s.usbipServer.SendScan(ctx, readerID, code, charDelay, true)
				mu.Lock()
				allResults = append(allResults, res)
				mu.Unlock()
				if interval > 0 && n < count {
					t := time.NewTimer(time.Duration(interval) * time.Millisecond)
					select {
					case <-ctx.Done():
						t.Stop()
						return
					case <-t.C:
					}
				}
			}
		}(rIdx, id)
	}

	wg.Wait()
	errorsCount := 0
	for _, r := range allResults {
		if r.Error != "" {
			errorsCount++
		}
	}
	return map[string]any{
		"total_scans": len(allResults),
		"errors":      errorsCount,
		"elapsed_ms":  time.Since(start).Milliseconds(),
		"results":     allResults,
	}
}

// REST handlers
func (s *Server) handleListReaders(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"readers": s.usbipServer.List()})
}

func (s *Server) handleCreateReader(w http.ResponseWriter, r *http.Request) {
	var a createReaderArgs
	if err := json.NewDecoder(r.Body).Decode(&a); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	out, err := s.doCreateReader(a)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) handleDeleteReader(w http.ResponseWriter, r *http.Request) {
	out, err := s.doRemoveReader(r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAttach(w http.ResponseWriter, r *http.Request) {
	var a struct {
		ReaderID string `json:"reader_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&a)
	writeJSON(w, http.StatusOK, s.doAttach(a.ReaderID))
}

func (s *Server) handleDetach(w http.ResponseWriter, r *http.Request) {
	var a struct {
		ReaderID string `json:"reader_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&a)
	writeJSON(w, http.StatusOK, s.doDetach(a.ReaderID))
}

func (s *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	var a sendScanArgs
	if err := json.NewDecoder(r.Body).Decode(&a); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	charDelay := 2
	if a.CharDelayMs != nil {
		charDelay = *a.CharDelayMs
	}
	pressEnter := true
	if a.PressEnter != nil {
		pressEnter = *a.PressEnter
	}
	res := s.usbipServer.SendScan(r.Context(), a.ReaderID, a.Code, charDelay, pressEnter)
	code := http.StatusOK
	if res.Error != "" {
		code = http.StatusBadRequest
	}
	writeJSON(w, code, res)
}

func (s *Server) handleScanSimultaneous(w http.ResponseWriter, r *http.Request) {
	var a simultaneousArgs
	if err := json.NewDecoder(r.Body).Decode(&a); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	charDelay := 2
	if a.CharDelayMs != nil {
		charDelay = *a.CharDelayMs
	}
	pressEnter := true
	if a.PressEnter != nil {
		pressEnter = *a.PressEnter
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"results": s.usbipServer.SendSimultaneous(r.Context(), a.Scans, charDelay, a.StaggerMs, pressEnter),
	})
}

func (s *Server) handleDriverStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.driverMgr.DriverStatus())
}

func parseHexUint16(s string) (uint16, bool) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.ToLower(s), "0x"))
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 16, 16)
	if err != nil {
		return 0, false
	}
	return uint16(v), true
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
