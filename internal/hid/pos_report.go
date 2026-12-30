package hid

// POSReport representa um pacote HID POS Barcode Scanner de 64 bytes (Report ID 0x02).
type POSReport = [64]byte

const (
	POSReportIDStatus uint8 = 0x01
	POSReportIDData   uint8 = 0x02

	// Prefixo de comprimento e simbologia Code 128 no payload do report de 63 bytes:
	// [0] = reportID (0x02)
	// [1] = dataLen (neste pacote, máx. 56)
	// [2..4] = Symbology ID (AIM Code 128: "]C0" -> 0x00, 0x45, 0x30 ou bytes ASCII)
	// [5..60] = payload ASCII do código de barras
	// [61..62] = reservado
	// [63] = flag de continuação (0x01 se houver próximo pacote, 0x00 no último)
	posMaxChunk = 56
)

// EncodePOSReports converte um código de barras em um ou mais pacotes HID POS de 64 bytes.
func EncodePOSReports(code string) []POSReport {
	raw := []byte(code)
	if len(raw) == 0 {
		return nil
	}

	var reports []POSReport
	for offset := 0; offset < len(raw); offset += posMaxChunk {
		end := offset + posMaxChunk
		hasMore := false
		if end < len(raw) {
			hasMore = true
		} else {
			end = len(raw)
		}
		chunk := raw[offset:end]

		var rep POSReport
		rep[0] = POSReportIDData
		rep[1] = uint8(len(chunk))
		rep[2] = 0x00
		rep[3] = 0x45 // 'E' - Code 128 marker
		rep[4] = 0x30 // '0'
		copy(rep[5:5+len(chunk)], chunk)
		if hasMore {
			rep[63] = 0x01
		}
		reports = append(reports, rep)
	}
	return reports
}
