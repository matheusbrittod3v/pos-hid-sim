package usbip

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net"
	"pos-hid-sim/internal/hid"
	"sync"
	"time"
)

// ScannerSnapshot descreve o estado atual de um leitor virtual para MCP/REST.
type ScannerSnapshot struct {
	ID         string          `json:"id"`
	BusID      string          `json:"bus_id"`
	Name       string          `json:"name"`
	Brand      string          `json:"manufacturer"`
	Product    string          `json:"product"`
	Serial     string          `json:"serial"`
	VendorID   string          `json:"vendor_id"`
	ProductID  string          `json:"product_id"`
	Mode       hid.ScannerMode `json:"mode"`
	Attached   bool            `json:"attached"`
	Configured bool            `json:"configured"`
	ScanCount  uint64          `json:"scan_count"`
	LastCode   string          `json:"last_code,omitempty"`
	LastScanAt string          `json:"last_scan_at,omitempty"`
}

type pendingURB struct {
	seqnum uint32
	devID  uint32
	ep     uint32
	maxLen uint32
}

type epState struct {
	urbs    []pendingURB
	reports [][]byte
}

// VirtualScanner mantém o estado USB/IP e filas HID de um leitor virtual isolado.
type VirtualScanner struct {
	Profile hid.ScannerProfile
	DevNum  uint32

	mu         sync.Mutex
	conn       net.Conn
	writeMu    sync.Mutex
	configured bool
	configVal  uint8
	idleRate   map[int]uint8
	protocol   map[int]uint8
	eps        map[uint32]*epState

	scanMu     sync.Mutex
	scanCount  uint64
	lastCode   string
	lastScanAt time.Time
}

// NewVirtualScanner inicializa um leitor virtual pronto para aceitar anexação USB/IP.
func NewVirtualScanner(profile hid.ScannerProfile, devNum uint32) *VirtualScanner {
	profile.Mode = hid.NormalizeMode(profile.Mode)
	return &VirtualScanner{
		Profile:  profile,
		DevNum:   devNum,
		idleRate: make(map[int]uint8),
		protocol: make(map[int]uint8),
		eps: map[uint32]*epState{
			1: {},
			2: {},
		},
	}
}

// Snapshot devolve uma cópia segura do estado do leitor.
func (vs *VirtualScanner) Snapshot() ScannerSnapshot {
	vs.mu.Lock()
	defer vs.mu.Unlock()

	snap := ScannerSnapshot{
		ID:         vs.Profile.ID,
		BusID:      vs.Profile.BusID,
		Name:       vs.Profile.Name,
		Brand:      vs.Profile.Manufacturer,
		Product:    vs.Profile.Product,
		Serial:     vs.Profile.Serial,
		VendorID:   fmt.Sprintf("0x%04X", vs.Profile.VendorID),
		ProductID:  fmt.Sprintf("0x%04X", vs.Profile.ProductID),
		Mode:       vs.Profile.Mode,
		Attached:   vs.conn != nil,
		Configured: vs.configured,
		ScanCount:  vs.scanCount,
		LastCode:   vs.lastCode,
	}
	if !vs.lastScanAt.IsZero() {
		snap.LastScanAt = vs.lastScanAt.Format(time.RFC3339Nano)
	}
	return snap
}

// AttachConn assume uma conexão TCP após OP_REP_IMPORT e processa URBs até desconexão.
func (vs *VirtualScanner) AttachConn(conn net.Conn) error {
	vs.mu.Lock()
	if vs.conn != nil {
		_ = vs.conn.Close()
	}
	vs.conn = conn
	vs.configured = false
	vs.configVal = 0
	vs.eps[1] = &epState{}
	vs.eps[2] = &epState{}
	vs.mu.Unlock()

	defer func() {
		vs.mu.Lock()
		if vs.conn == conn {
			vs.conn = nil
			vs.configured = false
			vs.eps[1] = &epState{}
			vs.eps[2] = &epState{}
		}
		vs.mu.Unlock()
		_ = conn.Close()
		log.Printf("[USB/IP] Leitor %s (%s) desconectado", vs.Profile.ID, vs.Profile.BusID)
	}()

	log.Printf("[USB/IP] Leitor %s (%s) anexado via %s", vs.Profile.ID, vs.Profile.BusID, conn.RemoteAddr())

	for {
		hdr, err := ReadCommandHeader(conn)
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}

		switch hdr.Command {
		case CmdSubmit:
			var outData []byte
			if hdr.Dir == DirOut && hdr.TransferBufLen > 0 {
				outData = make([]byte, hdr.TransferBufLen)
				if _, err := io.ReadFull(conn, outData); err != nil {
					return err
				}
			}
			if err := vs.handleSubmit(conn, hdr, outData); err != nil {
				return err
			}
		case CmdUnlink:
			if err := vs.handleUnlink(conn, hdr); err != nil {
				return err
			}
		}
	}
}

// Disconnect fecha a conexão USB/IP ativa do leitor (se houver).
func (vs *VirtualScanner) Disconnect() {
	vs.mu.Lock()
	c := vs.conn
	vs.conn = nil
	vs.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}

// IsAttached informa se há um cliente USB/IP anexado ao leitor.
func (vs *VirtualScanner) IsAttached() bool {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	return vs.conn != nil
}

// SendScan transmite um código de barras simultaneamente pela interface Keyboard (teclas + Enter)
// e pela interface POS Barcode Scanner (se habilitadas no modo do perfil).
func (vs *VirtualScanner) SendScan(ctx context.Context, code string, charDelayMs int, pressEnter bool) (int64, error) {
	if code == "" {
		return 0, fmt.Errorf("código de barras vazio")
	}
	if charDelayMs < 0 {
		charDelayMs = 0
	}

	vs.scanMu.Lock()
	defer vs.scanMu.Unlock()

	if !vs.IsAttached() {
		return 0, fmt.Errorf("leitor %s (%s) não está anexado via USB/IP", vs.Profile.ID, vs.Profile.BusID)
	}

	start := time.Now()

	// Enfileira pacote(s) POS HID imediatamente (se a interface POS existir).
	if posEP := uint32(vs.Profile.POSEndpoint()); posEP > 0 {
		for _, rep := range hid.EncodePOSReports(code) {
			data := make([]byte, len(rep))
			copy(data, rep[:])
			if err := vs.enqueueOrSendReport(posEP, data); err != nil {
				return time.Since(start).Milliseconds(), err
			}
		}
	}

	// Envia relatórios HID Keyboard com espaçamento configurado entre teclas.
	if kbdEP := uint32(vs.Profile.KeyboardEndpoint()); kbdEP > 0 {
		reports := hid.EncodeKeyboardReports(code, pressEnter)
		for i, rep := range reports {
			if ctx.Err() != nil {
				return time.Since(start).Milliseconds(), ctx.Err()
			}
			data := make([]byte, len(rep))
			copy(data, rep[:])
			if err := vs.enqueueOrSendReport(kbdEP, data); err != nil {
				return time.Since(start).Milliseconds(), err
			}
			if charDelayMs > 0 && i < len(reports)-1 {
				timer := time.NewTimer(time.Duration(charDelayMs) * time.Millisecond)
				select {
				case <-ctx.Done():
					timer.Stop()
					return time.Since(start).Milliseconds(), ctx.Err()
				case <-timer.C:
				}
			}
		}
	}

	dur := time.Since(start).Milliseconds()
	vs.mu.Lock()
	vs.scanCount++
	vs.lastCode = code
	vs.lastScanAt = time.Now()
	vs.mu.Unlock()
	return dur, nil
}

func (vs *VirtualScanner) handleSubmit(conn net.Conn, hdr USBIPHeader, outData []byte) error {
	if hdr.EP == 0 {
		return vs.handleControl(conn, hdr, outData)
	}

	if hdr.Dir != DirIn {
		// Ignora OUT de interrupt (ex.: LEDs do teclado) com sucesso imediato.
		return vs.writeFrame(conn, EncodeRetSubmit(hdr.Seqnum, hdr.DevID, hdr.Dir, hdr.EP, StatusOK, uint32(len(outData)), nil))
	}

	vs.mu.Lock()
	st, ok := vs.eps[hdr.EP]
	if !ok {
		vs.mu.Unlock()
		return vs.writeFrame(conn, EncodeRetSubmit(hdr.Seqnum, hdr.DevID, DirIn, hdr.EP, ErrnoPipe, 0, nil))
	}
	if len(st.reports) > 0 {
		rep := st.reports[0]
		st.reports = st.reports[1:]
		vs.mu.Unlock()
		payload := truncBytes(rep, int(hdr.TransferBufLen))
		return vs.writeFrame(conn, EncodeRetSubmit(hdr.Seqnum, hdr.DevID, DirIn, hdr.EP, StatusOK, uint32(len(payload)), payload))
	}
	// Sem dados no momento: mantém o URB pendente até chegar um scan ou UNLINK.
	st.urbs = append(st.urbs, pendingURB{
		seqnum: hdr.Seqnum,
		devID:  hdr.DevID,
		ep:     hdr.EP,
		maxLen: hdr.TransferBufLen,
	})
	vs.mu.Unlock()
	return nil
}

func (vs *VirtualScanner) handleUnlink(conn net.Conn, hdr USBIPHeader) error {
	cancelled := false
	vs.mu.Lock()
	for _, st := range vs.eps {
		for i, u := range st.urbs {
			if u.seqnum == hdr.UnlinkSeqnum {
				st.urbs = append(st.urbs[:i], st.urbs[i+1:]...)
				cancelled = true
				break
			}
		}
		if cancelled {
			break
		}
	}
	vs.mu.Unlock()

	status := StatusOK
	if cancelled {
		status = ErrnoConnReset
	}
	return vs.writeFrame(conn, EncodeRetUnlink(hdr.Seqnum, hdr.DevID, hdr.Dir, hdr.EP, status))
}

func (vs *VirtualScanner) enqueueOrSendReport(ep uint32, data []byte) error {
	vs.mu.Lock()
	conn := vs.conn
	if conn == nil {
		vs.mu.Unlock()
		return fmt.Errorf("leitor %s desconectado durante envio", vs.Profile.ID)
	}
	st := vs.eps[ep]
	if st == nil {
		vs.mu.Unlock()
		return fmt.Errorf("endpoint %d inválido", ep)
	}
	if len(st.urbs) > 0 {
		urb := st.urbs[0]
		st.urbs = st.urbs[1:]
		vs.mu.Unlock()
		payload := truncBytes(data, int(urb.maxLen))
		return vs.writeFrame(conn, EncodeRetSubmit(urb.seqnum, urb.devID, DirIn, urb.ep, StatusOK, uint32(len(payload)), payload))
	}
	// Limite de segurança para não acumular memória caso o host ainda não esteja lendo.
	if len(st.reports) > 2048 {
		st.reports = st.reports[1:]
	}
	st.reports = append(st.reports, data)
	vs.mu.Unlock()
	return nil
}

func (vs *VirtualScanner) handleControl(conn net.Conn, hdr USBIPHeader, outData []byte) error {
	bmRequestType := hdr.Setup[0]
	bRequest := hdr.Setup[1]
	wValue := binary.LittleEndian.Uint16(hdr.Setup[2:4])
	wIndex := binary.LittleEndian.Uint16(hdr.Setup[4:6])
	wLength := int(binary.LittleEndian.Uint16(hdr.Setup[6:8]))

	reqType := (bmRequestType >> 5) & 0x03 // 0=Std, 1=Class, 2=Vendor
	isIn := (bmRequestType & 0x80) != 0

	var payload []byte
	status := StatusOK

	switch reqType {
	case 0: // Standard USB Requests
		payload, status = vs.handleStandardRequest(bRequest, wValue, wIndex, isIn)
	case 1: // HID Class Requests
		payload, status = vs.handleHIDClassRequest(bRequest, wValue, wIndex, isIn)
	default: // Vendor requests (ex.: MS OS Descriptor) -> STALL limpo
		status = ErrnoPipe
	}

	if status != StatusOK {
		return vs.writeFrame(conn, EncodeRetSubmit(hdr.Seqnum, hdr.DevID, hdr.Dir, 0, status, 0, nil))
	}

	if isIn {
		resp := truncBytes(payload, wLength)
		return vs.writeFrame(conn, EncodeRetSubmit(hdr.Seqnum, hdr.DevID, DirIn, 0, StatusOK, uint32(len(resp)), resp))
	}
	return vs.writeFrame(conn, EncodeRetSubmit(hdr.Seqnum, hdr.DevID, DirOut, 0, StatusOK, uint32(len(outData)), nil))
}

func (vs *VirtualScanner) handleStandardRequest(bRequest uint8, wValue uint16, wIndex uint16, isIn bool) ([]byte, int32) {
	switch bRequest {
	case 0x00: // GET_STATUS
		return []byte{0x00, 0x00}, StatusOK
	case 0x01, 0x03: // CLEAR_FEATURE, SET_FEATURE
		return nil, StatusOK
	case 0x05: // SET_ADDRESS
		return nil, StatusOK
	case 0x06: // GET_DESCRIPTOR
		if !isIn {
			return nil, ErrnoPipe
		}
		descType := uint8(wValue >> 8)
		descIdx := uint8(wValue & 0xFF)
		switch descType {
		case 0x01: // Device
			return vs.Profile.DeviceDescriptor(), StatusOK
		case 0x02: // Configuration
			return vs.Profile.ConfigurationDescriptor(), StatusOK
		case 0x03: // String
			if data, ok := vs.Profile.StringDescriptor(descIdx); ok {
				return data, StatusOK
			}
			return nil, ErrnoPipe
		case 0x21: // HID Descriptor
			if data, ok := vs.Profile.HIDDescriptorForInterface(int(wIndex)); ok {
				return data, StatusOK
			}
			return nil, ErrnoPipe
		case 0x22: // HID Report Descriptor
			if data, ok := vs.Profile.ReportDescriptorForInterface(int(wIndex)); ok {
				return data, StatusOK
			}
			return nil, ErrnoPipe
		default: // Device Qualifier (0x06), BOS (0x0F), etc. -> STALL esperado pelo Windows
			return nil, ErrnoPipe
		}
	case 0x08: // GET_CONFIGURATION
		vs.mu.Lock()
		val := vs.configVal
		vs.mu.Unlock()
		return []byte{val}, StatusOK
	case 0x09: // SET_CONFIGURATION
		vs.mu.Lock()
		vs.configVal = uint8(wValue & 0xFF)
		vs.configured = vs.configVal > 0
		vs.mu.Unlock()
		return nil, StatusOK
	case 0x0A: // GET_INTERFACE
		return []byte{0x00}, StatusOK
	case 0x0B: // SET_INTERFACE
		return nil, StatusOK
	default:
		return nil, ErrnoPipe
	}
}

func (vs *VirtualScanner) handleHIDClassRequest(bRequest uint8, wValue uint16, wIndex uint16, isIn bool) ([]byte, int32) {
	iface := int(wIndex)
	switch bRequest {
	case 0x01: // GET_REPORT
		if !isIn {
			return nil, ErrnoPipe
		}
		reportID := uint8(wValue & 0xFF)
		if iface == vs.Profile.POSInterfaceIndex() && reportID == hid.POSReportIDStatus {
			return []byte{hid.POSReportIDStatus, 0x01}, StatusOK
		}
		if iface == vs.Profile.KeyboardInterfaceIndex() {
			return make([]byte, 8), StatusOK
		}
		return []byte{reportID, 0x00}, StatusOK
	case 0x02: // GET_IDLE
		vs.mu.Lock()
		rate := vs.idleRate[iface]
		vs.mu.Unlock()
		return []byte{rate}, StatusOK
	case 0x03: // GET_PROTOCOL
		vs.mu.Lock()
		proto, ok := vs.protocol[iface]
		if !ok {
			proto = 1 // Report protocol por padrão
		}
		vs.mu.Unlock()
		return []byte{proto}, StatusOK
	case 0x09: // SET_REPORT (LEDs ou Feature)
		return nil, StatusOK
	case 0x0A: // SET_IDLE
		vs.mu.Lock()
		vs.idleRate[iface] = uint8(wValue >> 8)
		vs.mu.Unlock()
		return nil, StatusOK
	case 0x0B: // SET_PROTOCOL
		vs.mu.Lock()
		vs.protocol[iface] = uint8(wValue & 0xFF)
		vs.mu.Unlock()
		return nil, StatusOK
	default:
		return nil, ErrnoPipe
	}
}

func (vs *VirtualScanner) writeFrame(conn net.Conn, frame []byte) error {
	vs.writeMu.Lock()
	defer vs.writeMu.Unlock()
	_, err := conn.Write(frame)
	return err
}

func truncBytes(src []byte, maxLen int) []byte {
	if maxLen <= 0 || len(src) <= maxLen {
		return src
	}
	return src[:maxLen]
}
