package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"pos-hid-sim/internal/hid"
	"pos-hid-sim/internal/mcp"
	"pos-hid-sim/internal/usbip"
	"pos-hid-sim/internal/winattach"
	"strconv"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	sub := os.Args[1]
	args := os.Args[2:]

	switch sub {
	case "serve":
		runServe(args)
	case "driver-status":
		runDriverStatus()
	case "install-driver":
		runInstallDriver()
	case "attach":
		runAttachCLI(args)
	case "detach":
		runDetachCLI(args)
	case "mcp-stdio":
		runMCPStdio(args)
	case "-h", "--help", "help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "Subcomando desconhecido: %q\n\n", sub)
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`STAF Virtual POS/HID Barcode Scanner Simulator (USB/IP + MCP)

Uso:
  pos-hid-sim serve [opções]       Inicia servidor USB/IP (:3240) + MCP/HTTP (:9470)
  pos-hid-sim driver-status        Verifica usbip-win2, hidscanner.inf e dispositivos PnP
  pos-hid-sim install-driver       Instala o driver assinado vadimgrn.usbip-win2 via winget
  pos-hid-sim attach [bus-id]      Anexa um leitor (ou todos 1-1..1-4) no Windows
  pos-hid-sim detach [bus-id]      Desanexa um leitor (ou todos) do Windows
  pos-hid-sim mcp-stdio --url URL  Ponte MCP stdio -> HTTP remoto`)
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	usbipAddr := fs.String("usbip-addr", "0.0.0.0:3240", "Endereço TCP do servidor USB/IP")
	httpAddr := fs.String("http-addr", "0.0.0.0:9470", "Endereço HTTP do servidor MCP (/mcp) e REST (/api/*)")
	readersCount := fs.Int("readers", 4, "Quantidade inicial de leitores virtuais (ex.: 4)")
	modeStr := fs.String("mode", string(hid.ModeComposite), "Modo USB dos leitores: composite, keyboard ou pos")
	autoAttach := fs.Bool("auto-attach", false, "Anexa automaticamente os leitores no Windows via usbip-win2")
	_ = fs.Parse(args)

	mode := hid.NormalizeMode(hid.ScannerMode(*modeStr))
	profiles := hid.DefaultProfiles(*readersCount, mode)

	_, portStr, err := net.SplitHostPort(*usbipAddr)
	usbipPort := 3240
	if err == nil {
		if p, convErr := strconv.Atoi(portStr); convErr == nil {
			usbipPort = p
		}
	}

	usbipServer := usbip.NewServer(*usbipAddr, profiles)
	driverMgr := winattach.NewManager("127.0.0.1", usbipPort)
	mcpServer := mcp.NewServer(usbipServer, driverMgr)

	httpSrv := &http.Server{
		Addr:    *httpAddr,
		Handler: mcpServer.Handler(),
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	errCh := make(chan error, 2)
	go func() {
		errCh <- usbipServer.ListenAndServe(ctx)
	}()
	go func() {
		log.Printf("[MCP/HTTP] Servidor ativo em http://%s (MCP: POST /mcp | REST: /api/*)", *httpAddr)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	if *autoAttach {
		go func() {
			time.Sleep(800 * time.Millisecond)
			busIDs := make([]string, 0, len(profiles))
			for _, p := range profiles {
				busIDs = append(busIDs, p.BusID)
			}
			log.Printf("[Auto-Attach] Anexando %d leitor(es) virtuais no Windows...", len(busIDs))
			for _, res := range driverMgr.AttachAll(busIDs) {
				if res.Success {
					log.Printf("[Auto-Attach] BusID %s OK (porta %s): %s", res.BusID, res.Port, res.Message)
				} else {
					log.Printf("[Auto-Attach] BusID %s FALHA: %s", res.BusID, res.Error)
				}
			}
		}()
	}

	select {
	case <-ctx.Done():
		log.Println("Encerrando simulador...")
	case err := <-errCh:
		if err != nil {
			log.Printf("Erro fatal: %v", err)
		}
		cancel()
	}

	if *autoAttach {
		log.Println("Desanexando leitores virtuais do Windows...")
		_ = driverMgr.DetachAll()
	}
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer shutdownCancel()
	_ = httpSrv.Shutdown(shutdownCtx)
}

func runDriverStatus() {
	mgr := winattach.NewManager("127.0.0.1", 3240)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(mgr.DriverStatus())
}

func runInstallDriver() {
	mgr := winattach.NewManager("127.0.0.1", 3240)
	msg, err := mgr.InstallDriver()
	if msg != "" {
		fmt.Println(msg)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERRO: %v\n", err)
		os.Exit(1)
	}
}

func runAttachCLI(args []string) {
	mgr := winattach.NewManager("127.0.0.1", 3240)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if len(args) > 0 {
		_ = enc.Encode(mgr.Attach(args[0]))
		return
	}
	_ = enc.Encode(mgr.AttachAll([]string{"1-1", "1-2", "1-3", "1-4"}))
}

func runDetachCLI(args []string) {
	mgr := winattach.NewManager("127.0.0.1", 3240)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if len(args) > 0 {
		_ = enc.Encode(mgr.DetachByBusID(args[0]))
		return
	}
	_ = enc.Encode(mgr.DetachAll())
}

func runMCPStdio(args []string) {
	fs := flag.NewFlagSet("mcp-stdio", flag.ExitOnError)
	url := fs.String("url", "http://192.168.1.6:9470/mcp", "URL do endpoint MCP HTTP remoto")
	_ = fs.Parse(args)
	if err := mcp.RunStdioBridge(*url); err != nil {
		fmt.Fprintf(os.Stderr, "ERRO mcp-stdio: %v\n", err)
		os.Exit(1)
	}
}
