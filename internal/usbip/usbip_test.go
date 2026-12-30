package usbip

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"pos-hid-sim/internal/hid"
	"testing"
	"time"
)

func TestUSBIPHandshakeAndControlAndUnlink(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv := NewServer("127.0.0.1:0", hid.DefaultProfiles(2, hid.ModeComposite))
	go func() { _ = srv.ListenAndServe(ctx) }()

	deadline := time.Now().Add(2 * time.Second)
	for srv.Addr() == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	addr := srv.Addr()
	if addr == "" {
		t.Fatal("servidor USB/IP não iniciou")
	}

	// 1. OP_REQ_DEVLIST
	c1, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	var req [8]byte
	binary.BigEndian.PutUint16(req[0:2], Version)
	binary.BigEndian.PutUint16(req[2:4], OpReqDevlist)
	_, _ = c1.Write(req[:])

	var rep [12]byte
	if _, err := io.ReadFull(c1, rep[:]); err != nil {
		t.Fatal(err)
	}
	if cmd := binary.BigEndian.Uint16(rep[2:4]); cmd != OpRepDevlist {
		t.Fatalf("esperado OP_REP_DEVLIST, obtido 0x%x", cmd)
	}
	if count := binary.BigEndian.Uint32(rep[8:12]); count != 2 {
		t.Fatalf("esperado 2 dispositivos, obtido %d", count)
	}
	_ = c1.Close()

	// 2. OP_REQ_IMPORT para 1-1
	c2, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()

	var imp [8 + 32]byte
	binary.BigEndian.PutUint16(imp[0:2], Version)
	binary.BigEndian.PutUint16(imp[2:4], OpReqImport)
	copy(imp[8:], "1-1")
	_, _ = c2.Write(imp[:])

	var impRep [8 + 312]byte
	if _, err := io.ReadFull(c2, impRep[:]); err != nil {
		t.Fatal(err)
	}
	if status := binary.BigEndian.Uint32(impRep[4:8]); status != 0 {
		t.Fatalf("import falhou: status=%d", status)
	}

	// 3. GET_DESCRIPTOR (Device) na EP0
	var submit [48]byte
	binary.BigEndian.PutUint32(submit[0:4], CmdSubmit)
	binary.BigEndian.PutUint32(submit[4:8], 1)     // seqnum
	binary.BigEndian.PutUint32(submit[12:16], DirIn)
	binary.BigEndian.PutUint32(submit[16:20], 0)   // EP0
	binary.BigEndian.PutUint32(submit[24:28], 18)  // transfer_buffer_length
	submit[40] = 0x80                              // IN, Standard, Device
	submit[41] = 0x06                              // GET_DESCRIPTOR
	binary.LittleEndian.PutUint16(submit[42:44], 0x0100)
	binary.LittleEndian.PutUint16(submit[46:48], 18)
	_, _ = c2.Write(submit[:])

	var ret [48 + 18]byte
	if _, err := io.ReadFull(c2, ret[:]); err != nil {
		t.Fatal(err)
	}
	if actual := binary.BigEndian.Uint32(ret[24:28]); actual != 18 {
		t.Fatalf("esperado 18 bytes do Device Descriptor, obtido %d", actual)
	}

	// 4. URB IN pendente na EP1 + CMD_UNLINK
	var ep1Sub [48]byte
	binary.BigEndian.PutUint32(ep1Sub[0:4], CmdSubmit)
	binary.BigEndian.PutUint32(ep1Sub[4:8], 7)
	binary.BigEndian.PutUint32(ep1Sub[12:16], DirIn)
	binary.BigEndian.PutUint32(ep1Sub[16:20], 1)
	binary.BigEndian.PutUint32(ep1Sub[24:28], 8)
	_, _ = c2.Write(ep1Sub[:])

	time.Sleep(30 * time.Millisecond)

	var unlink [48]byte
	binary.BigEndian.PutUint32(unlink[0:4], CmdUnlink)
	binary.BigEndian.PutUint32(unlink[4:8], 8)
	binary.BigEndian.PutUint32(unlink[20:24], 7) // unlink_seqnum
	_, _ = c2.Write(unlink[:])

	var unlinkRet [48]byte
	if _, err := io.ReadFull(c2, unlinkRet[:]); err != nil {
		t.Fatal(err)
	}
	if st := int32(binary.BigEndian.Uint32(unlinkRet[20:24])); st != ErrnoConnReset {
		t.Fatalf("esperado -ECONNRESET (%d) no RET_UNLINK, obtido %d", ErrnoConnReset, st)
	}

	// 5. Envio real de scan com URB pendente na EP1 (Keyboard) e EP2 (POS)
	var ep1Scan [48]byte
	binary.BigEndian.PutUint32(ep1Scan[0:4], CmdSubmit)
	binary.BigEndian.PutUint32(ep1Scan[4:8], 10)
	binary.BigEndian.PutUint32(ep1Scan[12:16], DirIn)
	binary.BigEndian.PutUint32(ep1Scan[16:20], 1)
	binary.BigEndian.PutUint32(ep1Scan[24:28], 8)
	_, _ = c2.Write(ep1Scan[:])

	time.Sleep(30 * time.Millisecond)

	go func() {
		res := srv.SendScan(ctx, "reader-1", "9", 0, false)
		if res.Error != "" {
			t.Errorf("erro no SendScan: %s", res.Error)
		}
	}()

	var scanRet [48 + 8]byte
	if _, err := io.ReadFull(c2, scanRet[:]); err != nil {
		t.Fatal(err)
	}
	// '9' = usage 0x26
	if scanRet[48+2] != 0x26 {
		t.Fatalf("usage esperado para '9' = 0x26, obtido 0x%02X", scanRet[48+2])
	}
}
