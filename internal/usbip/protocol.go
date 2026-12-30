package usbip

import (
	"encoding/binary"
	"fmt"
	"io"
	"pos-hid-sim/internal/hid"
)

const (
	Version uint16 = 0x0111 // USB/IP protocol v1.1.1

	OpReqDevlist uint16 = 0x8005
	OpRepDevlist uint16 = 0x0005
	OpReqImport  uint16 = 0x8003
	OpRepImport  uint16 = 0x0003

	CmdSubmit uint32 = 0x0001
	CmdUnlink uint32 = 0x0002
	RetSubmit uint32 = 0x0003
	RetUnlink uint32 = 0x0004

	DirOut uint32 = 0
	DirIn  uint32 = 1

	SpeedFull uint32 = 2
	SpeedHigh uint32 = 3

	StatusOK        int32 = 0
	ErrnoPipe       int32 = -32  // -EPIPE (USB STALL)
	ErrnoConnReset  int32 = -104 // -ECONNRESET (URB unlinked)
	StatusNoDevice  uint32 = 1

	headerSize = 48
)

// USBIPHeader representa o cabeçalho comum de 48 bytes de CMD/RET SUBMIT e UNLINK.
type USBIPHeader struct {
	Command uint32
	Seqnum  uint32
	DevID   uint32
	Dir     uint32
	EP      uint32

	// Para CMD_SUBMIT:
	TransferFlags  uint32
	TransferBufLen uint32
	StartFrame     uint32
	NumPackets     uint32
	Interval       uint32
	Setup          [8]byte

	// Para CMD_UNLINK:
	UnlinkSeqnum uint32
}

// ReadOpHeader lê version (2B), command (2B) e status (4B) de mensagens OP_*.
func ReadOpHeader(r io.Reader) (version uint16, cmd uint16, status uint32, err error) {
	var buf [8]byte
	if _, err = io.ReadFull(r, buf[:]); err != nil {
		return 0, 0, 0, err
	}
	version = binary.BigEndian.Uint16(buf[0:2])
	cmd = binary.BigEndian.Uint16(buf[2:4])
	status = binary.BigEndian.Uint32(buf[4:8])
	return version, cmd, status, nil
}

// WriteOpDevlistReply envia OP_REP_DEVLIST com todos os leitores virtuais exportados.
func WriteOpDevlistReply(w io.Writer, profiles []hid.ScannerProfile) error {
	total := 12
	for _, p := range profiles {
		total += 312 + int(p.NumInterfaces())*4
	}
	buf := make([]byte, 0, total)

	var head [12]byte
	binary.BigEndian.PutUint16(head[0:2], Version)
	binary.BigEndian.PutUint16(head[2:4], OpRepDevlist)
	binary.BigEndian.PutUint32(head[4:8], 0) // status OK
	binary.BigEndian.PutUint32(head[8:12], uint32(len(profiles)))
	buf = append(buf, head[:]...)

	for i, p := range profiles {
		buf = append(buf, encodeUSBDevice(p, uint32(i+1), true)...)
	}
	_, err := w.Write(buf)
	return err
}

// WriteOpImportReply envia OP_REP_IMPORT para um leitor específico (ou erro caso não encontrado).
func WriteOpImportReply(w io.Writer, p *hid.ScannerProfile, devNum uint32) error {
	var head [8]byte
	binary.BigEndian.PutUint16(head[0:2], Version)
	binary.BigEndian.PutUint16(head[2:4], OpRepImport)
	if p == nil {
		binary.BigEndian.PutUint32(head[4:8], StatusNoDevice)
		_, err := w.Write(head[:])
		return err
	}
	binary.BigEndian.PutUint32(head[4:8], 0)
	buf := make([]byte, 0, 8+312)
	buf = append(buf, head[:]...)
	buf = append(buf, encodeUSBDevice(*p, devNum, false)...)
	_, err := w.Write(buf)
	return err
}

// ReadBusID lê os 32 bytes de busid de OP_REQ_IMPORT e remove bytes nulos finais.
func ReadBusID(r io.Reader) (string, error) {
	var raw [32]byte
	if _, err := io.ReadFull(r, raw[:]); err != nil {
		return "", err
	}
	end := len(raw)
	for i, b := range raw {
		if b == 0 {
			end = i
			break
		}
	}
	return string(raw[:end]), nil
}

// ReadCommandHeader lê um cabeçalho USB/IP de 48 bytes (CMD_SUBMIT / CMD_UNLINK).
func ReadCommandHeader(r io.Reader) (USBIPHeader, error) {
	var raw [headerSize]byte
	if _, err := io.ReadFull(r, raw[:]); err != nil {
		return USBIPHeader{}, err
	}
	h := USBIPHeader{
		Command: binary.BigEndian.Uint32(raw[0:4]),
		Seqnum:  binary.BigEndian.Uint32(raw[4:8]),
		DevID:   binary.BigEndian.Uint32(raw[8:12]),
		Dir:     binary.BigEndian.Uint32(raw[12:16]),
		EP:      binary.BigEndian.Uint32(raw[16:20]),
	}
	switch h.Command {
	case CmdSubmit:
		h.TransferFlags = binary.BigEndian.Uint32(raw[20:24])
		h.TransferBufLen = binary.BigEndian.Uint32(raw[24:28])
		h.StartFrame = binary.BigEndian.Uint32(raw[28:32])
		h.NumPackets = binary.BigEndian.Uint32(raw[32:36])
		h.Interval = binary.BigEndian.Uint32(raw[36:40])
		copy(h.Setup[:], raw[40:48])
	case CmdUnlink:
		h.UnlinkSeqnum = binary.BigEndian.Uint32(raw[20:24])
	default:
		return USBIPHeader{}, fmt.Errorf("comando USB/IP desconhecido: 0x%x", h.Command)
	}
	return h, nil
}

// EncodeRetSubmit serializa USBIP_RET_SUBMIT (48 bytes + payload opcional para transferências IN).
// Conforme usbip_pack_ret_submit do kernel Linux, devid/direction/ep vão zerados na resposta.
func EncodeRetSubmit(seqnum uint32, _ uint32, _ uint32, _ uint32, status int32, actualLen uint32, payload []byte) []byte {
	out := make([]byte, headerSize+len(payload))
	binary.BigEndian.PutUint32(out[0:4], RetSubmit)
	binary.BigEndian.PutUint32(out[4:8], seqnum)
	// out[8:20] (devid, direction, ep) permanecem 0 conforme especificação USB/IP v1.1.1
	binary.BigEndian.PutUint32(out[20:24], uint32(status))
	binary.BigEndian.PutUint32(out[24:28], actualLen)
	binary.BigEndian.PutUint32(out[28:32], 0) // start_frame
	binary.BigEndian.PutUint32(out[32:36], 0) // number_of_packets
	binary.BigEndian.PutUint32(out[36:40], 0) // error_count
	if len(payload) > 0 {
		copy(out[headerSize:], payload)
	}
	return out
}

// EncodeRetUnlink serializa USBIP_RET_UNLINK (48 bytes).
// Conforme usbip_pack_ret_unlink do kernel Linux, devid/direction/ep vão zerados na resposta.
func EncodeRetUnlink(seqnum uint32, _ uint32, _ uint32, _ uint32, status int32) []byte {
	out := make([]byte, headerSize)
	binary.BigEndian.PutUint32(out[0:4], RetUnlink)
	binary.BigEndian.PutUint32(out[4:8], seqnum)
	// out[8:20] (devid, direction, ep) permanecem 0 conforme especificação USB/IP v1.1.1
	binary.BigEndian.PutUint32(out[20:24], uint32(status))
	return out
}

// encodeUSBDevice codifica struct usbip_usb_device (312 bytes) + interfaces opcionais (4 bytes cada).
func encodeUSBDevice(p hid.ScannerProfile, devNum uint32, includeInterfaces bool) []byte {
	size := 312
	if includeInterfaces {
		size += int(p.NumInterfaces()) * 4
	}
	buf := make([]byte, size)

	// path (256 bytes)
	pathStr := fmt.Sprintf("/sys/devices/pci0000:00/0000:00:14.0/usb1/%s", p.BusID)
	copy(buf[0:256], pathStr)

	// busid (32 bytes)
	copy(buf[256:288], p.BusID)

	binary.BigEndian.PutUint32(buf[288:292], 1)          // busnum
	binary.BigEndian.PutUint32(buf[292:296], devNum)     // devnum
	binary.BigEndian.PutUint32(buf[296:300], SpeedFull)  // speed (USB Full Speed 12Mbps)
	binary.BigEndian.PutUint16(buf[300:302], p.VendorID) // idVendor
	binary.BigEndian.PutUint16(buf[302:304], p.ProductID)
	binary.BigEndian.PutUint16(buf[304:306], 0x0100) // bcdDevice
	buf[306] = 0x00                                  // bDeviceClass
	buf[307] = 0x00                                  // bDeviceSubClass
	buf[308] = 0x00                                  // bDeviceProtocol
	buf[309] = 1                                     // bConfigurationValue
	buf[310] = 1                                     // bNumConfigurations
	buf[311] = p.NumInterfaces()                     // bNumInterfaces

	if includeInterfaces {
		offset := 312
		if p.KeyboardInterfaceIndex() >= 0 {
			buf[offset] = 0x03   // HID
			buf[offset+1] = 0x01 // Boot
			buf[offset+2] = 0x01 // Keyboard
			buf[offset+3] = 0x00
			offset += 4
		}
		if p.POSInterfaceIndex() >= 0 {
			buf[offset] = 0x03   // HID
			buf[offset+1] = 0x00 // No subclass
			buf[offset+2] = 0x00 // POS Barcode Scanner
			buf[offset+3] = 0x00
		}
	}
	return buf
}
