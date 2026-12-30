//go:build !windows

package winattach

import "runtime"

type otherManager struct{}

// NewManager devolve um gerenciador informativo para macOS/Linux.
func NewManager(_ string, _ int) Manager {
	return &otherManager{}
}

func (m *otherManager) DriverStatus() DriverStatus {
	return DriverStatus{
		Platform:  runtime.GOOS,
		Supported: false,
		Message:   "Auto-attach Windows (usbip-win2 + hidscanner.inf) está disponível apenas no Windows. Em " + runtime.GOOS + ", este servidor ainda expõe USB/IP :3240 e MCP :9470 normalmente.",
	}
}

func (m *otherManager) InstallDriver() (string, error) {
	return "Instalação do driver usbip-win2 só é necessária no Windows.", nil
}

func (m *otherManager) Attach(busID string) AttachResult {
	return AttachResult{BusID: busID, Success: false, Error: "não suportado em " + runtime.GOOS}
}

func (m *otherManager) DetachByBusID(busID string) AttachResult {
	return AttachResult{BusID: busID, Success: false, Error: "não suportado em " + runtime.GOOS}
}

func (m *otherManager) AttachAll(busIDs []string) []AttachResult {
	out := make([]AttachResult, 0, len(busIDs))
	for _, id := range busIDs {
		out = append(out, m.Attach(id))
	}
	return out
}

func (m *otherManager) DetachAll() []AttachResult {
	return []AttachResult{{Success: false, Error: "não suportado em " + runtime.GOOS}}
}
