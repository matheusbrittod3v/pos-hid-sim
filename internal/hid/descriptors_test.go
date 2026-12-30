package hid

import (
	"encoding/binary"
	"testing"
)

func TestDescriptorsAndModes(t *testing.T) {
	profiles := DefaultProfiles(4, ModeComposite)
	if len(profiles) != 4 {
		t.Fatalf("esperado 4 perfis, obtido %d", len(profiles))
	}

	// Confirma os 4 VIDs reconhecidos pelo rasp-go
	expectedVIDs := []uint16{0x0C2E, 0x05E0, 0x05F9, 0x1EAB}
	for i, p := range profiles {
		if p.VendorID != expectedVIDs[i] {
			t.Errorf("perfil %d: VID esperado 0x%04X, obtido 0x%04X", i, expectedVIDs[i], p.VendorID)
		}
		dev := p.DeviceDescriptor()
		if len(dev) != 18 || dev[1] != 0x01 {
			t.Fatalf("DeviceDescriptor inválido: len=%d type=0x%02X", len(dev), dev[1])
		}
		cfg := p.ConfigurationDescriptor()
		if len(cfg) != 59 {
			t.Fatalf("ConfigDescriptor composite esperado 59 bytes, obtido %d", len(cfg))
		}
		if total := int(binary.LittleEndian.Uint16(cfg[2:4])); total != 59 {
			t.Fatalf("wTotalLength esperado 59, obtido %d", total)
		}
		if cfg[4] != 2 {
			t.Fatalf("bNumInterfaces esperado 2, obtido %d", cfg[4])
		}
	}

	kbdOnly := DefaultProfiles(1, ModeKeyboard)[0]
	if len(kbdOnly.ConfigurationDescriptor()) != 34 {
		t.Fatalf("ConfigDescriptor keyboard esperado 34 bytes, obtido %d", len(kbdOnly.ConfigurationDescriptor()))
	}
	posOnly := DefaultProfiles(1, ModePOS)[0]
	if len(posOnly.ConfigurationDescriptor()) != 34 {
		t.Fatalf("ConfigDescriptor pos esperado 34 bytes, obtido %d", len(posOnly.ConfigurationDescriptor()))
	}

	if len(KeyboardReportDescriptor) != 63 {
		t.Fatalf("KeyboardReportDescriptor esperado 63 bytes, obtido %d", len(KeyboardReportDescriptor))
	}
	if POSReportDescriptor[0] != 0x05 || POSReportDescriptor[1] != 0x8C || POSReportDescriptor[2] != 0x09 || POSReportDescriptor[3] != 0x02 {
		t.Fatalf("POSReportDescriptor deve iniciar com Usage Page 0x8C e Usage 0x02")
	}
}

func TestKeymapAndPOSReports(t *testing.T) {
	reports := EncodeKeyboardReports("Ab1-", true)
	// 4 chars + Enter = 5 teclas = 10 reports (down/up)
	if len(reports) != 10 {
		t.Fatalf("esperado 10 key reports, obtido %d", len(reports))
	}
	// 'A' exige Shift + usage 0x04
	if reports[0][0] != ModLeftShift || reports[0][2] != 0x04 {
		t.Fatalf("mapeamento de 'A' inválido: %v", reports[0])
	}
	// Enter
	if reports[8][2] != KeyEnter {
		t.Fatalf("Enter esperado 0x%02X, obtido 0x%02X", KeyEnter, reports[8][2])
	}

	pos := EncodePOSReports("7895921700091")
	if len(pos) != 1 {
		t.Fatalf("esperado 1 POS report, obtido %d", len(pos))
	}
	if pos[0][0] != POSReportIDData || int(pos[0][1]) != 13 {
		t.Fatalf("cabeçalho POS inválido: id=%d len=%d", pos[0][0], pos[0][1])
	}
	if got := string(pos[0][5:18]); got != "7895921700091" {
		t.Fatalf("payload POS esperado 7895921700091, obtido %q", got)
	}
}
