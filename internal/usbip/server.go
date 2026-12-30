package usbip

import (
	"context"
	"fmt"
	"log"
	"net"
	"pos-hid-sim/internal/hid"
	"sort"
	"strings"
	"sync"
	"time"
)

// SimultaneousItem representa uma leitura disparada em paralelo por leitor.
type SimultaneousItem struct {
	ReaderID string `json:"reader_id"`
	Code     string `json:"code"`
}

// ScanResult resume o resultado de envio de um código de barras em um leitor virtual.
type ScanResult struct {
	ReaderID   string `json:"reader_id"`
	BusID      string `json:"bus_id"`
	Code       string `json:"code"`
	DurationMs int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
}

// Server expõe múltiplos leitores virtuais simultâneos pelo protocolo USB/IP v1.1.1.
type Server struct {
	mu         sync.RWMutex
	scanners   map[string]*VirtualScanner
	nextDevNum uint32
	listener   net.Listener
	listenAddr string
}

// NewServer cria um servidor USB/IP carregado com os perfis iniciais.
func NewServer(listenAddr string, initial []hid.ScannerProfile) *Server {
	s := &Server{
		scanners:   make(map[string]*VirtualScanner, len(initial)),
		nextDevNum: 1,
		listenAddr: listenAddr,
	}
	for _, p := range initial {
		_, _ = s.AddReader(p)
	}
	return s
}

// ListenAndServe inicia o listener TCP (com TCP_NODELAY) até o contexto ser cancelado.
func (s *Server) ListenAndServe(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.listenAddr)
	if err != nil {
		return fmt.Errorf("falha ao escutar USB/IP em %s: %w", s.listenAddr, err)
	}
	s.mu.Lock()
	s.listener = ln
	s.mu.Unlock()

	log.Printf("[USB/IP] Servidor v1.1.1 ativo em %s", ln.Addr().String())

	go func() {
		<-ctx.Done()
		_ = ln.Close()
		s.mu.RLock()
		for _, vs := range s.scanners {
			vs.Disconnect()
		}
		s.mu.RUnlock()
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.SetNoDelay(true)
		}
		go s.handleConn(conn)
	}
}

// Addr retorna o endereço real escutado (útil em testes com porta :0).
func (s *Server) Addr() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.listener == nil {
		return ""
	}
	return s.listener.Addr().String()
}

// AddReader registra um novo leitor virtual dinamicamente.
func (s *Server) AddReader(profile hid.ScannerProfile) (ScannerSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	id := strings.TrimSpace(profile.ID)
	if id == "" {
		id = fmt.Sprintf("reader-%d", s.nextDevNum)
		profile.ID = id
	}
	if _, exists := s.scanners[id]; exists {
		return ScannerSnapshot{}, fmt.Errorf("leitor %q já existe", id)
	}
	if strings.TrimSpace(profile.BusID) == "" {
		profile.BusID = s.allocateBusIDLocked()
	}
	for _, existing := range s.scanners {
		if existing.Profile.BusID == profile.BusID {
			return ScannerSnapshot{}, fmt.Errorf("bus_id %q já está em uso por %q", profile.BusID, existing.Profile.ID)
		}
	}
	if profile.Name == "" {
		profile.Name = fmt.Sprintf("Leitor %s (%s)", id, profile.Product)
	}
	if profile.Serial == "" {
		profile.Serial = fmt.Sprintf("STAF-VIRT-%04d", s.nextDevNum)
	}
	vs := NewVirtualScanner(profile, s.nextDevNum)
	s.nextDevNum++
	s.scanners[id] = vs
	return vs.Snapshot(), nil
}

// RemoveReader desconecta e remove um leitor virtual pelo ID.
func (s *Server) RemoveReader(id string) (hid.ScannerProfile, error) {
	s.mu.Lock()
	vs, ok := s.scanners[id]
	if !ok {
		s.mu.Unlock()
		return hid.ScannerProfile{}, fmt.Errorf("leitor %q não encontrado", id)
	}
	delete(s.scanners, id)
	s.mu.Unlock()
	vs.Disconnect()
	return vs.Profile, nil
}

// Get retorna o snapshot de um leitor específico.
func (s *Server) Get(id string) (ScannerSnapshot, bool) {
	s.mu.RLock()
	vs, ok := s.scanners[id]
	s.mu.RUnlock()
	if !ok {
		return ScannerSnapshot{}, false
	}
	return vs.Snapshot(), true
}

// List retorna todos os leitores virtuais ordenados por BusID.
func (s *Server) List() []ScannerSnapshot {
	s.mu.RLock()
	out := make([]ScannerSnapshot, 0, len(s.scanners))
	for _, vs := range s.scanners {
		out = append(out, vs.Snapshot())
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		return out[i].BusID < out[j].BusID
	})
	return out
}

// Profiles retorna todos os perfis ordenados por BusID.
func (s *Server) Profiles() []hid.ScannerProfile {
	s.mu.RLock()
	out := make([]hid.ScannerProfile, 0, len(s.scanners))
	for _, vs := range s.scanners {
		out = append(out, vs.Profile)
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		return out[i].BusID < out[j].BusID
	})
	return out
}

// SendScan dispara um código de barras em um único leitor virtual.
func (s *Server) SendScan(ctx context.Context, readerID, code string, charDelayMs int, pressEnter bool) ScanResult {
	s.mu.RLock()
	vs, ok := s.scanners[readerID]
	s.mu.RUnlock()
	if !ok {
		return ScanResult{ReaderID: readerID, Code: code, Error: fmt.Sprintf("leitor %q não encontrado", readerID)}
	}
	dur, err := vs.SendScan(ctx, code, charDelayMs, pressEnter)
	res := ScanResult{
		ReaderID:   vs.Profile.ID,
		BusID:      vs.Profile.BusID,
		Code:       code,
		DurationMs: dur,
	}
	if err != nil {
		res.Error = err.Error()
	}
	return res
}

// SendSimultaneous dispara leituras em paralelo real (barreira de largada) ou escalonadas por staggerMs.
func (s *Server) SendSimultaneous(ctx context.Context, items []SimultaneousItem, charDelayMs int, staggerMs int, pressEnter bool) []ScanResult {
	results := make([]ScanResult, len(items))
	if len(items) == 0 {
		return results
	}

	startCh := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(len(items))

	for i, item := range items {
		go func(idx int, it SimultaneousItem) {
			defer wg.Done()
			<-startCh
			if staggerMs > 0 && idx > 0 {
				delay := time.Duration(idx*staggerMs) * time.Millisecond
				timer := time.NewTimer(delay)
				select {
				case <-ctx.Done():
					timer.Stop()
					results[idx] = ScanResult{ReaderID: it.ReaderID, Code: it.Code, Error: ctx.Err().Error()}
					return
				case <-timer.C:
				}
			}
			results[idx] = s.SendScan(ctx, it.ReaderID, it.Code, charDelayMs, pressEnter)
		}(i, item)
	}

	close(startCh)
	wg.Wait()
	return results
}

func (s *Server) handleConn(conn net.Conn) {
	_, cmd, _, err := ReadOpHeader(conn)
	if err != nil {
		_ = conn.Close()
		return
	}

	switch cmd {
	case OpReqDevlist:
		profiles := s.Profiles()
		_ = WriteOpDevlistReply(conn, profiles)
		_ = conn.Close()
	case OpReqImport:
		busID, err := ReadBusID(conn)
		if err != nil {
			_ = conn.Close()
			return
		}
		vs := s.findByBusID(busID)
		if vs == nil {
			_ = WriteOpImportReply(conn, nil, 0)
			_ = conn.Close()
			return
		}
		if err := WriteOpImportReply(conn, &vs.Profile, vs.DevNum); err != nil {
			_ = conn.Close()
			return
		}
		if err := vs.AttachConn(conn); err != nil {
			log.Printf("[USB/IP] Erro na sessão %s: %v", busID, err)
		}
	default:
		_ = conn.Close()
	}
}

func (s *Server) findByBusID(busID string) *VirtualScanner {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, vs := range s.scanners {
		if vs.Profile.BusID == busID {
			return vs
		}
	}
	return nil
}

func (s *Server) allocateBusIDLocked() string {
	used := make(map[string]struct{}, len(s.scanners))
	for _, vs := range s.scanners {
		used[vs.Profile.BusID] = struct{}{}
	}
	for n := 1; n < 256; n++ {
		candidate := fmt.Sprintf("1-%d", n)
		if _, busy := used[candidate]; !busy {
			return candidate
		}
	}
	return fmt.Sprintf("1-%d", len(s.scanners)+1)
}
