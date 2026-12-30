package winattach

// PnPDevice representa uma entrada visível no Gerenciador de Dispositivos do Windows.
type PnPDevice struct {
	Class        string `json:"class"`
	FriendlyName string `json:"friendly_name"`
	Status       string `json:"status"`
	InstanceID   string `json:"instance_id"`
	ProblemCode  int    `json:"problem_code,omitempty"`
}

// AttachedPort descreve uma porta virtual USB/IP atualmente anexada.
type AttachedPort struct {
	Port  string `json:"port"`
	BusID string `json:"bus_id"`
}

// DriverStatus resume a disponibilidade do driver usbip-win2 e hidscanner.inf.
type DriverStatus struct {
	Platform             string         `json:"platform"`
	Supported            bool           `json:"supported"`
	USBIPExePath         string         `json:"usbip_exe_path,omitempty"`
	USBIPInstalled       bool           `json:"usbip_installed"`
	USBIPVersion         string         `json:"usbip_version,omitempty"`
	HIDScannerInfPresent bool           `json:"hidscanner_inf_present"`
	AttachedPorts        []AttachedPort `json:"attached_ports,omitempty"`
	PnPDevices           []PnPDevice    `json:"pnp_devices,omitempty"`
	Message              string         `json:"message,omitempty"`
}

// AttachResult informa o resultado de attach/detach por BusID.
type AttachResult struct {
	BusID   string `json:"bus_id"`
	Port    string `json:"port,omitempty"`
	Success bool   `json:"success"`
	Skipped bool   `json:"skipped,omitempty"`
	Message string `json:"message,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Manager abstrai o controle de drivers e anexação USB/IP local.
type Manager interface {
	DriverStatus() DriverStatus
	InstallDriver() (string, error)
	Attach(busID string) AttachResult
	DetachByBusID(busID string) AttachResult
	AttachAll(busIDs []string) []AttachResult
	DetachAll() []AttachResult
}
