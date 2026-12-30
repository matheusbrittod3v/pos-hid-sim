package hid

import (
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf16"
)

// ScannerMode define quais interfaces USB o leitor virtual expõe.
type ScannerMode string

const (
	ModeComposite ScannerMode = "composite" // Interface 0: HID Keyboard + Interface 1: POS Barcode Scanner (hidscanner.inf)
	ModeKeyboard  ScannerMode = "keyboard"  // Apenas Interface 0: HID Keyboard (UP:0001_U:0006)
	ModePOS       ScannerMode = "pos"       // Apenas Interface 0: POS Barcode Scanner (UP:008C_U:0002)
)

// ScannerProfile descreve a identidade USB de um leitor virtual.
type ScannerProfile struct {
	ID           string      `json:"id"`
	BusID        string      `json:"bus_id"`
	Name         string      `json:"name"`
	Manufacturer string      `json:"manufacturer"`
	Product      string      `json:"product"`
	Serial       string      `json:"serial"`
	VendorID     uint16      `json:"vendor_id"`
	ProductID    uint16      `json:"product_id"`
	Mode         ScannerMode `json:"mode"`
}

// BrandPreset agrupa VID/PID e nomes reconhecidos pelo FriendlyHIDName do rasp-go.
type BrandPreset struct {
	Manufacturer string
	Product      string
	VendorID     uint16
	ProductID    uint16
	SerialPrefix string
}

var BrandPresets = map[string]BrandPreset{
	"honeywell": {
		Manufacturer: "Honeywell Imaging & Mobility",
		Product:      "Voyager 1200g",
		VendorID:     0x0C2E,
		ProductID:    0x0B61,
		SerialPrefix: "STAF-HNW",
	},
	"zebra": {
		Manufacturer: "Zebra Technologies",
		Product:      "DS2208 Digital Scanner",
		VendorID:     0x05E0,
		ProductID:    0x1200,
		SerialPrefix: "STAF-ZBR",
	},
	"datalogic": {
		Manufacturer: "Datalogic ADC, Inc.",
		Product:      "QuickScan QD2430",
		VendorID:     0x05F9,
		ProductID:    0x2204,
		SerialPrefix: "STAF-DLG",
	},
	"newland": {
		Manufacturer: "Newland Auto-ID",
		Product:      "HR22 Dorada",
		VendorID:     0x1EAB,
		ProductID:    0x0003,
		SerialPrefix: "STAF-NWL",
	},
	"generic": {
		Manufacturer: "STAF Virtual Devices",
		Product:      "POS HID Barcode Scanner",
		VendorID:     0x1D6B,
		ProductID:    0x0104,
		SerialPrefix: "STAF-GEN",
	},
}

// DefaultProfiles gera N perfis padrão homologados no rasp-go (Honeywell, Zebra, Datalogic, Newland).
func DefaultProfiles(count int, mode ScannerMode) []ScannerProfile {
	if count <= 0 {
		return nil
	}
	if !IsValidMode(mode) {
		mode = ModeComposite
	}
	order := []string{"honeywell", "zebra", "datalogic", "newland"}
	profiles := make([]ScannerProfile, 0, count)
	for i := 0; i < count; i++ {
		brandKey := order[i%len(order)]
		preset := BrandPresets[brandKey]
		num := i + 1
		pid := preset.ProductID + uint16(i/len(order))
		profiles = append(profiles, ScannerProfile{
			ID:           fmt.Sprintf("reader-%d", num),
			BusID:        fmt.Sprintf("1-%d", num),
			Name:         fmt.Sprintf("Leitor #%d (%s)", num, preset.Product),
			Manufacturer: preset.Manufacturer,
			Product:      preset.Product,
			Serial:       fmt.Sprintf("%s-%04d", preset.SerialPrefix, num),
			VendorID:     preset.VendorID,
			ProductID:    pid,
			Mode:         mode,
		})
	}
	return profiles
}

// NormalizeMode valida/normaliza o modo de interface do leitor.
func NormalizeMode(mode ScannerMode) ScannerMode {
	switch ScannerMode(strings.ToLower(strings.TrimSpace(string(mode)))) {
	case ModeKeyboard:
		return ModeKeyboard
	case ModePOS:
		return ModePOS
	default:
		return ModeComposite
	}
}

// IsValidMode informa se o modo é suportado.
func IsValidMode(mode ScannerMode) bool {
	return mode == ModeComposite || mode == ModeKeyboard || mode == ModePOS
}

// KeyboardEndpoint retorna o número da endpoint IN (1 ou 2) da interface Keyboard, ou 0 se ausente.
func (p ScannerProfile) KeyboardEndpoint() uint8 {
	switch NormalizeMode(p.Mode) {
	case ModeComposite, ModeKeyboard:
		return 1
	default:
		return 0
	}
}

// POSEndpoint retorna o número da endpoint IN (1 ou 2) da interface POS Scanner, ou 0 se ausente.
func (p ScannerProfile) POSEndpoint() uint8 {
	switch NormalizeMode(p.Mode) {
	case ModeComposite:
		return 2
	case ModePOS:
		return 1
	default:
		return 0
	}
}

// KeyboardInterfaceIndex retorna o bInterfaceNumber da interface Keyboard, ou -1 se ausente.
func (p ScannerProfile) KeyboardInterfaceIndex() int {
	switch NormalizeMode(p.Mode) {
	case ModeComposite, ModeKeyboard:
		return 0
	default:
		return -1
	}
}

// POSInterfaceIndex retorna o bInterfaceNumber da interface POS, ou -1 se ausente.
func (p ScannerProfile) POSInterfaceIndex() int {
	switch NormalizeMode(p.Mode) {
	case ModeComposite:
		return 1
	case ModePOS:
		return 0
	default:
		return -1
	}
}

// NumInterfaces retorna o total de interfaces USB expostas.
func (p ScannerProfile) NumInterfaces() uint8 {
	if NormalizeMode(p.Mode) == ModeComposite {
		return 2
	}
	return 1
}

// KeyboardReportDescriptor é o descritor HID padrão USB Boot Keyboard (63 bytes).
// Report ID implícito (0): 8 bytes Input [modifier, reserved, key0..key5] + 1 byte Output (LEDs).
var KeyboardReportDescriptor = []byte{
	0x05, 0x01, // Usage Page (Generic Desktop Ctrls)
	0x09, 0x06, // Usage (Keyboard)
	0xA1, 0x01, // Collection (Application)
	0x05, 0x07, //   Usage Page (Kbrd/Keypad)
	0x19, 0xE0, //   Usage Minimum (0xE0 - Left Control)
	0x29, 0xE7, //   Usage Maximum (0xE7 - Right GUI)
	0x15, 0x00, //   Logical Minimum (0)
	0x25, 0x01, //   Logical Maximum (1)
	0x75, 0x01, //   Report Size (1)
	0x95, 0x08, //   Report Count (8)
	0x81, 0x02, //   Input (Data,Var,Abs) - Modifier byte
	0x95, 0x01, //   Report Count (1)
	0x75, 0x08, //   Report Size (8)
	0x81, 0x01, //   Input (Const,Array,Abs) - Reserved byte
	0x95, 0x05, //   Report Count (5)
	0x75, 0x01, //   Report Size (1)
	0x05, 0x08, //   Usage Page (LEDs)
	0x19, 0x01, //   Usage Minimum (Num Lock)
	0x29, 0x05, //   Usage Maximum (Kana)
	0x91, 0x02, //   Output (Data,Var,Abs) - LED report
	0x95, 0x01, //   Report Count (1)
	0x75, 0x03, //   Report Size (3)
	0x91, 0x01, //   Output (Const,Array,Abs) - LED padding
	0x95, 0x06, //   Report Count (6)
	0x75, 0x08, //   Report Size (8)
	0x15, 0x00, //   Logical Minimum (0)
	0x25, 0x65, //   Logical Maximum (101)
	0x05, 0x07, //   Usage Page (Kbrd/Keypad)
	0x19, 0x00, //   Usage Minimum (0x00)
	0x29, 0x65, //   Usage Maximum (0x65)
	0x81, 0x00, //   Input (Data,Array,Abs) - Keys
	0xC0, // End Collection
}

// POSReportDescriptor declara um leitor POS HID Barcode Scanner conforme
// USB-IF HID POS Usage Tables (Page 0x8C, Usage 0x02) -> casa com hidscanner.inf
// (HID_DEVICE_UP:008C_U:0002) nativo do Windows 10/11.
var POSReportDescriptor = []byte{
	0x05, 0x8C, // Usage Page (Bar Code Scanner Page)
	0x09, 0x02, // Usage (Bar Code Scanner)
	0xA1, 0x01, // Collection (Application)

	// Feature Report ID 0x01: Atributos/Status (1 byte)
	0x85, 0x01, //   Report ID (1)
	0x09, 0x03, //   Usage (Bar Code Badge Reader / Status)
	0x15, 0x00, //   Logical Minimum (0)
	0x26, 0xFF, 0x00, // Logical Maximum (255)
	0x75, 0x08, //   Report Size (8)
	0x95, 0x01, //   Report Count (1)
	0xB1, 0x02, //   Feature (Data,Var,Abs)

	// Input Report ID 0x02: Scan Data Report (63 bytes payload -> 64 bytes com Report ID)
	0x85, 0x02, //   Report ID (2)
	0x09, 0xF3, //   Usage (Decoded Data Report)
	0xA1, 0x02, //   Collection (Logical)
	0x09, 0xF5, //     Usage (Scan Data 1)
	0x15, 0x00, //     Logical Minimum (0)
	0x26, 0xFF, 0x00, //   Logical Maximum (255)
	0x75, 0x08, //     Report Size (8)
	0x95, 0x3F, //     Report Count (63)
	0x81, 0x02, //     Input (Data,Var,Abs)
	0xC0, //   End Collection

	0xC0, // End Collection
}

// DeviceDescriptor gera o Device Descriptor USB 2.0 (18 bytes).
func (p ScannerProfile) DeviceDescriptor() []byte {
	desc := make([]byte, 18)
	desc[0] = 18                         // bLength
	desc[1] = 0x01                       // bDescriptorType (Device)
	binary.LittleEndian.PutUint16(desc[2:4], 0x0200) // bcdUSB 2.00
	desc[4] = 0x00                       // bDeviceClass (defined at interface level)
	desc[5] = 0x00                       // bDeviceSubClass
	desc[6] = 0x00                       // bDeviceProtocol
	desc[7] = 64                         // bMaxPacketSize0
	binary.LittleEndian.PutUint16(desc[8:10], p.VendorID)
	binary.LittleEndian.PutUint16(desc[10:12], p.ProductID)
	binary.LittleEndian.PutUint16(desc[12:14], 0x0100) // bcdDevice 1.00
	desc[14] = 1                         // iManufacturer
	desc[15] = 2                         // iProduct
	desc[16] = 3                         // iSerialNumber
	desc[17] = 1                         // bNumConfigurations
	return desc
}

// HIDDescriptorForInterface devolve o HID Descriptor (9 bytes) da interface indicada.
func (p ScannerProfile) HIDDescriptorForInterface(ifaceIdx int) ([]byte, bool) {
	repDesc, ok := p.ReportDescriptorForInterface(ifaceIdx)
	if !ok {
		return nil, false
	}
	return buildHIDDescriptor(uint16(len(repDesc))), true
}

// ReportDescriptorForInterface devolve o HID Report Descriptor da interface indicada.
func (p ScannerProfile) ReportDescriptorForInterface(ifaceIdx int) ([]byte, bool) {
	if ifaceIdx == p.KeyboardInterfaceIndex() {
		return KeyboardReportDescriptor, true
	}
	if ifaceIdx == p.POSInterfaceIndex() {
		return POSReportDescriptor, true
	}
	return nil, false
}

// ConfigurationDescriptor gera o descritor completo de configuração USB (incluindo interfaces, HID e endpoints).
func (p ScannerProfile) ConfigurationDescriptor() []byte {
	var body []byte
	numIfaces := uint8(0)

	if kbdIdx := p.KeyboardInterfaceIndex(); kbdIdx >= 0 {
		epAddr := uint8(0x80) | p.KeyboardEndpoint()
		body = append(body, buildInterfaceBlock(
			uint8(kbdIdx),
			0x01, // Boot Interface SubClass
			0x01, // Keyboard Protocol
			4,    // iInterface ("STAF Virtual HID Keyboard")
			uint16(len(KeyboardReportDescriptor)),
			epAddr,
			8,  // wMaxPacketSize
			10, // bInterval (ms)
		)...)
		numIfaces++
	}

	if posIdx := p.POSInterfaceIndex(); posIdx >= 0 {
		epAddr := uint8(0x80) | p.POSEndpoint()
		body = append(body, buildInterfaceBlock(
			uint8(posIdx),
			0x00, // No SubClass
			0x00, // No Protocol (vendor/POS HID)
			5,    // iInterface ("STAF Virtual POS Barcode Scanner")
			uint16(len(POSReportDescriptor)),
			epAddr,
			64, // wMaxPacketSize
			10, // bInterval (ms)
		)...)
		numIfaces++
	}

	totalLen := 9 + len(body)
	cfg := make([]byte, 0, totalLen)
	header := make([]byte, 9)
	header[0] = 9    // bLength
	header[1] = 0x02 // bDescriptorType (Configuration)
	binary.LittleEndian.PutUint16(header[2:4], uint16(totalLen))
	header[4] = numIfaces // bNumInterfaces
	header[5] = 1         // bConfigurationValue
	header[6] = 0         // iConfiguration
	header[7] = 0x80      // bmAttributes (Bus Powered)
	header[8] = 50        // bMaxPower (100mA)

	cfg = append(cfg, header...)
	cfg = append(cfg, body...)
	return cfg
}

// StringDescriptor gera o descritor de string USB (UTF-16LE) para o índice informado.
func (p ScannerProfile) StringDescriptor(index uint8) ([]byte, bool) {
	if index == 0 {
		return []byte{0x04, 0x03, 0x09, 0x04}, true // en-US (0x0409)
	}
	var text string
	switch index {
	case 1:
		text = p.Manufacturer
	case 2:
		text = p.Product
	case 3:
		text = p.Serial
	case 4:
		text = "STAF Virtual HID Keyboard"
	case 5:
		text = "STAF Virtual POS Barcode Scanner"
	default:
		return nil, false
	}
	return encodeUSBString(text), true
}

func buildInterfaceBlock(ifaceNum, subClass, protocol, iIface uint8, reportDescLen uint16, epAddr uint8, maxPacket uint16, interval uint8) []byte {
	iface := []byte{
		9, 0x04, // bLength, bDescriptorType (Interface)
		ifaceNum,
		0,        // bAlternateSetting
		1,        // bNumEndpoints
		0x03,     // bInterfaceClass (HID)
		subClass, // bInterfaceSubClass
		protocol, // bInterfaceProtocol
		iIface,   // iInterface
	}
	hidDesc := buildHIDDescriptor(reportDescLen)
	ep := make([]byte, 7)
	ep[0] = 7      // bLength
	ep[1] = 0x05   // bDescriptorType (Endpoint)
	ep[2] = epAddr // bEndpointAddress (IN)
	ep[3] = 0x03   // bmAttributes (Interrupt)
	binary.LittleEndian.PutUint16(ep[4:6], maxPacket)
	ep[6] = interval

	out := make([]byte, 0, len(iface)+len(hidDesc)+len(ep))
	out = append(out, iface...)
	out = append(out, hidDesc...)
	out = append(out, ep...)
	return out
}

func buildHIDDescriptor(reportDescLen uint16) []byte {
	desc := make([]byte, 9)
	desc[0] = 9    // bLength
	desc[1] = 0x21 // bDescriptorType (HID)
	binary.LittleEndian.PutUint16(desc[2:4], 0x0111) // bcdHID 1.11
	desc[4] = 0x00 // bCountryCode
	desc[5] = 0x01 // bNumDescriptors
	desc[6] = 0x22 // bDescriptorType (Report)
	binary.LittleEndian.PutUint16(desc[7:9], reportDescLen)
	return desc
}

func encodeUSBString(s string) []byte {
	units := utf16.Encode([]rune(s))
	buf := make([]byte, 2+len(units)*2)
	buf[0] = byte(len(buf))
	buf[1] = 0x03 // bDescriptorType (String)
	for i, u := range units {
		binary.LittleEndian.PutUint16(buf[2+i*2:4+i*2], u)
	}
	return buf
}
