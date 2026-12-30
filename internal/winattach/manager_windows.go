//go:build windows

package winattach

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

type windowsManager struct {
	remoteHost string
	usbipPort  int
}

// NewManager cria o gerenciador real para Windows usando usbip-win2 (usbip.exe).
func NewManager(remoteHost string, usbipPort int) Manager {
	if strings.TrimSpace(remoteHost) == "" {
		remoteHost = "127.0.0.1"
	}
	if usbipPort <= 0 {
		usbipPort = 3240
	}
	return &windowsManager{remoteHost: remoteHost, usbipPort: usbipPort}
}

func findUSBIPExe() string {
	if p, err := exec.LookPath("usbip.exe"); err == nil && p != "" {
		return p
	}
	candidates := []string{
		`C:\Program Files\USBip\usbip.exe`,
		`C:\Program Files (x86)\USBip\usbip.exe`,
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

func hasHIDScannerInf() bool {
	matches, _ := filepath.Glob(`C:\Windows\System32\DriverStore\FileRepository\hidscanner.inf_*`)
	return len(matches) > 0
}

func (m *windowsManager) DriverStatus() DriverStatus {
	exe := findUSBIPExe()
	st := DriverStatus{
		Platform:             "windows",
		Supported:            true,
		USBIPExePath:         exe,
		USBIPInstalled:       exe != "",
		HIDScannerInfPresent: hasHIDScannerInf(),
	}
	if exe == "" {
		st.Message = "usbip-win2 não encontrado. Execute 'pos-hid-sim install-driver' (ou 'winget install -e --id vadimgrn.usbip-win2')."
		return st
	}
	if out, err := exec.Command(exe, "version").CombinedOutput(); err == nil {
		st.USBIPVersion = strings.TrimSpace(string(out))
	}
	st.AttachedPorts = m.listAttachedPorts(exe)
	st.PnPDevices = queryVirtualPnPDevices()
	st.Message = fmt.Sprintf("usbip-win2 OK | hidscanner.inf=%v | %d porta(s) anexada(s) | %d dispositivo(s) PnP",
		st.HIDScannerInfPresent, len(st.AttachedPorts), len(st.PnPDevices))
	return st
}

func (m *windowsManager) InstallDriver() (string, error) {
	if exe := findUSBIPExe(); exe != "" {
		return fmt.Sprintf("usbip-win2 já instalado em %s (hidscanner.inf nativo presente: %v)", exe, hasHIDScannerInf()), nil
	}
	cmd := exec.Command("winget", "install", "-e", "--id", "vadimgrn.usbip-win2",
		"--accept-package-agreements", "--accept-source-agreements")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("falha ao instalar usbip-win2 via winget: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return fmt.Sprintf("usbip-win2 instalado com sucesso. Se for a primeira instalação, reinicie o Windows antes de anexar leitores.\n%s", strings.TrimSpace(string(out))), nil
}

func (m *windowsManager) Attach(busID string) AttachResult {
	exe := findUSBIPExe()
	if exe == "" {
		return AttachResult{BusID: busID, Success: false, Error: "usbip.exe não encontrado — instale vadimgrn.usbip-win2"}
	}
	for _, p := range m.listAttachedPorts(exe) {
		if p.BusID == busID {
			return AttachResult{BusID: busID, Port: p.Port, Success: true, Skipped: true, Message: "já anexado"}
		}
	}
	args := []string{"attach", "-r", m.remoteHost, "-b", busID}
	if m.usbipPort != 3240 {
		args = append([]string{"-t", fmt.Sprintf("%d", m.usbipPort)}, args...)
	}
	out, err := exec.Command(exe, args...).CombinedOutput()
	msg := strings.TrimSpace(string(out))
	if err != nil {
		return AttachResult{BusID: busID, Success: false, Error: fmt.Sprintf("%v: %s", err, msg)}
	}
	port := ""
	for _, p := range m.listAttachedPorts(exe) {
		if p.BusID == busID {
			port = p.Port
			break
		}
	}
	return AttachResult{BusID: busID, Port: port, Success: true, Message: msg}
}

func (m *windowsManager) DetachByBusID(busID string) AttachResult {
	exe := findUSBIPExe()
	if exe == "" {
		return AttachResult{BusID: busID, Success: false, Error: "usbip.exe não encontrado"}
	}
	for _, p := range m.listAttachedPorts(exe) {
		if p.BusID == busID {
			out, err := exec.Command(exe, "detach", "-p", p.Port).CombinedOutput()
			msg := strings.TrimSpace(string(out))
			if err != nil {
				return AttachResult{BusID: busID, Port: p.Port, Success: false, Error: fmt.Sprintf("%v: %s", err, msg)}
			}
			return AttachResult{BusID: busID, Port: p.Port, Success: true, Message: msg}
		}
	}
	return AttachResult{BusID: busID, Success: true, Skipped: true, Message: "não estava anexado"}
}

func (m *windowsManager) AttachAll(busIDs []string) []AttachResult {
	results := make([]AttachResult, 0, len(busIDs))
	for _, id := range busIDs {
		results = append(results, m.Attach(id))
	}
	return results
}

func (m *windowsManager) DetachAll() []AttachResult {
	exe := findUSBIPExe()
	if exe == "" {
		return []AttachResult{{Success: false, Error: "usbip.exe não encontrado"}}
	}
	ports := m.listAttachedPorts(exe)
	if len(ports) == 0 {
		return []AttachResult{{Success: true, Skipped: true, Message: "nenhuma porta anexada"}}
	}
	results := make([]AttachResult, 0, len(ports))
	for _, p := range ports {
		out, err := exec.Command(exe, "detach", "-p", p.Port).CombinedOutput()
		msg := strings.TrimSpace(string(out))
		if err != nil {
			results = append(results, AttachResult{BusID: p.BusID, Port: p.Port, Success: false, Error: fmt.Sprintf("%v: %s", err, msg)})
		} else {
			results = append(results, AttachResult{BusID: p.BusID, Port: p.Port, Success: true, Message: msg})
		}
	}
	return results
}

var (
	rePortLine  = regexp.MustCompile(`(?i)Port\s+(\d+)\s*:`)
	reBusIDLine = regexp.MustCompile(`(?i)usbip://[^/]+/([0-9]+-[0-9.]+)`)
)

func (m *windowsManager) listAttachedPorts(exe string) []AttachedPort {
	out, err := exec.Command(exe, "port").CombinedOutput()
	if err != nil {
		return nil
	}
	var ports []AttachedPort
	curPort := ""
	for _, line := range strings.Split(string(out), "\n") {
		if pm := rePortLine.FindStringSubmatch(line); len(pm) == 2 {
			curPort = pm[1]
			continue
		}
		if bm := reBusIDLine.FindStringSubmatch(line); len(bm) == 2 && curPort != "" {
			ports = append(ports, AttachedPort{Port: curPort, BusID: bm[1]})
			curPort = ""
		}
	}
	return ports
}

func queryVirtualPnPDevices() []PnPDevice {
	script := `$devs = @(Get-PnpDevice -PresentOnly -ErrorAction SilentlyContinue | Where-Object { $_.InstanceId -match 'VID_0C2E|VID_05E0|VID_05F9|VID_1EAB|VID_1D6B&PID_0104' -or $_.Class -eq 'BarcodeScanner' -or $_.Class -eq 'POSBarcodeScanner' } | ForEach-Object { $prob = (Get-PnpDeviceProperty -InstanceId $_.InstanceId -KeyName 'DEVPKEY_Device_ProblemCode' -ErrorAction SilentlyContinue).Data; [PSCustomObject]@{ class=$_.Class; friendly_name=$_.FriendlyName; status=$_.Status; instance_id=$_.InstanceId; problem_code=[int]$prob } }); ConvertTo-Json -InputObject $devs -Compress`
	out, err := exec.Command("powershell", "-NoProfile", "-Command", script).Output()
	if err != nil {
		return nil
	}
	trimmed := strings.TrimSpace(string(out))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var devices []PnPDevice
	if err := json.Unmarshal([]byte(trimmed), &devices); err != nil {
		return nil
	}
	return devices
}
