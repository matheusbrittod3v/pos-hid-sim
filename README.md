<div align="center">

# 📡 pos-hid-sim

**Simulador Virtual de Leitores de Código de Barras USB POS/HID para Windows**

Emule múltiplos leitores físicos simultâneos no **Gerenciador de Dispositivos do Windows** via driver assinado `usbip-win2` + `hidscanner.inf` nativo, com controle total pela rede via **MCP (Model Context Protocol)** e API REST.

![Go 1.23+](https://img.shields.io/badge/Go-1.23%2B-00ADD8?style=for-the-badge&logo=go&logoColor=white)
![Zero Dependencies](https://img.shields.io/badge/Dependencies-Zero-10B981?style=for-the-badge)
![USB/IP v1.1.1](https://img.shields.io/badge/USB%2FIP-v1.1.1-2563EB?style=for-the-badge)
![MCP Streamable HTTP](https://img.shields.io/badge/MCP-Streamable%20HTTP-7C3AED?style=for-the-badge)
![License MIT](https://img.shields.io/badge/License-MIT-F59E0B?style=for-the-badge)

</div>

---

## 🎯 Por que este projeto existe?

Testar software de leitura de código de barras **multi-leitor** (como agentes de chão de fábrica, PDVs e sistemas com Windows Raw Input / `PosCx`) costuma exigir vários leitores físicos plugados na USB ao mesmo tempo.

O **`pos-hid-sim`** resolve isso em **Go puro (zero CGO, zero dependências externas)**:

- Cria dispositivos **USB Composite reais** no kernel do Windows via driver assinado **`usbip-win2`** (`usbip2_ude.sys`, sem exigir *Test Signing*).
- Cada leitor virtual aparece no **Gerenciador de Dispositivos** como:
  - **Interface 0 — `HID Keyboard Device` (`UP:0001_U:0006`)**: capturada como leitor físico independente pela **Windows Raw Input API** (`hDevice`).
  - **Interface 1 — `POS HID Barcode scanner` (`UP:008C_U:0002`)**: reconhecida pelo driver inbox **`hidscanner.inf`** (`PosCx0102`) da Microsoft.
- Expõe um **servidor MCP sobre HTTP (`POST /mcp`)** e uma **API REST** para disparar leituras isoladas, **simultâneas no mesmo milissegundo** (barreira de largada), testes de **sobreposição** e **stress tests** direto da rede ou por agentes de IA.

---

## 🏗️ Arquitetura

```mermaid
flowchart LR
    subgraph Cliente["Rede / Automação"]
        AI["Agente MCP / IDE"]
        CURL["curl / Scripts REST"]
        BRIDGE["pos-hid-sim mcp-stdio"]
    end

    subgraph Sim["pos-hid-sim (Windows / macOS / Linux)"]
        MCP["Servidor HTTP :9470\nMCP (/mcp) + REST (/api/*)"]
        USBIP["Servidor USB/IP v1.1.1\nTCP :3240 (TCP_NODELAY)"]
        VS["Leitores Virtuais\n(1-1 .. 1-N)"]
    end

    subgraph Win["Kernel & PnP do Windows 10/11"]
        DRV["usbip-win2\n(usbip2_ude.sys)"]
        KBD["HID Keyboard Device\n(UP:0001_U:0006)"]
        POS["POS HID Barcode scanner\n(hidscanner.inf / UP:008C_U:0002)"]
    end

    APP["Aplicação Alvo\n(Raw Input / PosCx)"]

    AI --> BRIDGE --> MCP
    AI --> MCP
    CURL --> MCP
    MCP --> VS
    USBIP --> VS
    USBIP <--> DRV
    DRV --> KBD --> APP
    DRV --> POS --> APP
```

---

## 🔌 Leitores Virtuais Padrão (`--readers 4`)

No modo padrão, o simulador sobe **4 leitores de marcas homologadas**, com VID, PID e número de série distintos para que a aplicação alvo identifique cada dispositivo individualmente:

| ID | BusID | Fabricante / Modelo | VID:PID | Serial USB | Modo Padrão |
| :--- | :---: | :--- | :---: | :--- | :---: |
| `reader-1` | `1-1` | Honeywell Voyager 1200g | `0C2E:0B61` | `STAF-HNW-0001` | `composite` |
| `reader-2` | `1-2` | Zebra DS2208 Digital Scanner | `05E0:1200` | `STAF-ZBR-0002` | `composite` |
| `reader-3` | `1-3` | Datalogic QuickScan QD2430 | `05F9:2204` | `STAF-DLG-0003` | `composite` |
| `reader-4` | `1-4` | Newland HR22 Dorada | `1EAB:0003` | `STAF-NWL-0004` | `composite` |

### Modos de interface suportados (`--mode`)

| Modo | Interfaces expostas | Uso ideal |
| :--- | :--- | :--- |
| **`composite`** *(padrão)* | HID Keyboard (`EP 0x81`) + POS Barcode Scanner (`EP 0x82`) | Simulação mais fiel: Raw Input + `hidscanner.inf` ao mesmo tempo |
| **`keyboard`** | Apenas HID Boot Keyboard (`EP 0x81`) | Testar aplicações *keyboard wedge* / Raw Input |
| **`pos`** | Apenas POS HID Barcode Scanner (`EP 0x81`) | Testar aplicações *Point of Sale* (`PosCx` / `BarcodeScanner`) |

---

## 🚀 Como Usar no Windows

### 1. Pré-requisito: driver `usbip-win2`

O `pos-hid-sim` utiliza o driver assinado [`vadimgrn/usbip-win2`](https://github.com/vadimgrn/usbip-win2) (compatível com Windows 10/11 x64 sem precisar ativar *Test Signing*). Você pode instalá-lo direto pelo próprio simulador:

```powershell
.\pos-hid-sim.exe install-driver
.\pos-hid-sim.exe driver-status
```

> Na primeira instalação do driver `usbip-win2` (ou na primeira vez que o Windows vincula o `hidscanner.inf` UMDF e exibe Código 14), basta **reiniciar o Windows uma vez** para ativar os dispositivos em estado `OK`.

### 2. Iniciar os 4 leitores virtuais

```powershell
# Sobe o servidor USB/IP (:3240) + MCP/REST (:9470) e anexa automaticamente os 4 leitores
.\pos-hid-sim.exe serve --readers 4 --mode composite --auto-attach
```

Ao pressionar `Ctrl+C`, todos os leitores virtuais são desanexados automaticamente de forma limpa.

### 3. Subcomandos da CLI

```text
pos-hid-sim serve [opções]       Inicia servidor USB/IP (:3240) + MCP/HTTP (:9470)
pos-hid-sim driver-status        Verifica usbip-win2, hidscanner.inf e dispositivos PnP
pos-hid-sim install-driver       Instala o driver assinado vadimgrn.usbip-win2 via winget
pos-hid-sim attach [bus-id]      Anexa um leitor específico (ou todos 1-1..1-4)
pos-hid-sim detach [bus-id]      Desanexa um leitor específico (ou todos)
pos-hid-sim mcp-stdio --url URL  Ponte MCP stdio -> HTTP remoto na rede
```

Flags principais de `serve`:
- `--usbip-addr` (padrão `0.0.0.0:3240`): endereço TCP do servidor USB/IP.
- `--http-addr` (padrão `0.0.0.0:9470`): endereço HTTP do MCP (`/mcp`) e REST (`/api/*`).
- `--readers` (padrão `4`): quantidade inicial de leitores virtuais.
- `--mode` (padrão `composite`): `composite`, `keyboard` ou `pos`.
- `--auto-attach`: anexa automaticamente os leitores no Windows ao iniciar.

### 4. Liberar porta no Firewall (para acesso remoto via MCP)

```powershell
New-NetFirewallRule -DisplayName "POS-HID-SIM MCP (9470)" `
  -Direction Inbound -Protocol TCP -LocalPort 9470 -Action Allow
```

---

## 🤖 Servidor MCP na Rede (`POST /mcp`)

O servidor implementa **MCP Streamable HTTP (JSON-RPC 2.0)** em `http://<IP-DO-WINDOWS>:9470/mcp` com suporte a `initialize`, `notifications/initialized`, `ping`, `tools/list` e `tools/call`.

### Ferramentas MCP disponíveis

| Tool | Descrição |
| :--- | :--- |
| `list_readers` | Lista todos os leitores virtuais, BusIDs, VID/PID, status de anexação e contagem de bipes |
| `create_reader` | Cria dinamicamente um novo leitor virtual (`honeywell`, `zebra`, `datalogic`, `newland`, `generic`) |
| `remove_reader` | Desanexa no Windows e remove um leitor virtual pelo `reader_id` |
| `attach_readers` | Anexa um leitor específico ou todos no Gerenciador de Dispositivos |
| `detach_readers` | Desanexa um leitor específico ou todos do Windows |
| `send_scan` | Dispara um código de barras em um leitor específico (com `char_delay_ms` e `press_enter`) |
| `send_simultaneous_scans` | Dispara múltiplos leitores **em paralelo real** (barreira de largada) ou escalonados por `stagger_ms` |
| `run_stress_test` | Executa bateria de carga paralela com N leituras por leitor |
| `driver_status` | Verifica `usbip-win2`, `hidscanner.inf`, portas anexadas e dispositivos PnP ativos |

### Exemplos prontos com `curl`

**1. Scan simples no leitor #1:**
```bash
curl -s -X POST http://192.168.1.6:9470/mcp \
  -H "Content-Type: application/json" \
  -d '{
    "jsonrpc": "2.0",
    "id": 1,
    "method": "tools/call",
    "params": {
      "name": "send_scan",
      "arguments": {
        "reader_id": "reader-1",
        "code": "7895921700011",
        "char_delay_ms": 2,
        "press_enter": true
      }
    }
  }'
```

**2. 4 leituras simultâneas (isolamento multi-leitor sem embaralhar dígitos):**
```bash
curl -s -X POST http://192.168.1.6:9470/mcp \
  -H "Content-Type: application/json" \
  -d '{
    "jsonrpc": "2.0",
    "id": 2,
    "method": "tools/call",
    "params": {
      "name": "send_simultaneous_scans",
      "arguments": {
        "scans": [
          { "reader_id": "reader-1", "code": "7895921701001" },
          { "reader_id": "reader-2", "code": "7895921702002" },
          { "reader_id": "reader-3", "code": "7895921703003" },
          { "reader_id": "reader-4", "code": "7895921704004" }
        ],
        "char_delay_ms": 2,
        "stagger_ms": 0,
        "press_enter": true
      }
    }
  }'
```

**3. Teste de sobreposição (mesmo código em 2 leitores em `300 ms`):**
```bash
curl -s -X POST http://192.168.1.6:9470/mcp \
  -H "Content-Type: application/json" \
  -d '{
    "jsonrpc": "2.0",
    "id": 3,
    "method": "tools/call",
    "params": {
      "name": "send_simultaneous_scans",
      "arguments": {
        "scans": [
          { "reader_id": "reader-1", "code": "7895921709999" },
          { "reader_id": "reader-2", "code": "7895921709999" }
        ],
        "stagger_ms": 300
      }
    }
  }'
```

### Conectar cliente MCP (`stdio` → HTTP remoto)

Para clientes MCP que operam via `stdio` (Cursor, Claude Desktop, Antigravity, etc.):

```json
{
  "mcpServers": {
    "pos-hid-sim": {
      "command": "/caminho/para/pos-hid-sim-darwin",
      "args": ["mcp-stdio", "--url", "http://192.168.1.6:9470/mcp"]
    }
  }
}
```

---

## 🌐 API REST

Além do MCP, o mesmo servidor na porta `9470` oferece endpoints HTTP diretos:

| Método | Rota | Descrição |
| :---: | :--- | :--- |
| `GET` | `/health` | Status do serviço e contagem de leitores anexados |
| `GET` | `/api/readers` | Lista todos os leitores virtuais |
| `POST` | `/api/readers` | Cria um novo leitor virtual |
| `DELETE` | `/api/readers/{id}` | Remove um leitor virtual |
| `POST` | `/api/attach` | Anexa um ou todos os leitores no Windows |
| `POST` | `/api/detach` | Desanexa um ou todos os leitores |
| `POST` | `/api/scan` | Envia um código de barras em um leitor |
| `POST` | `/api/scan/simultaneous` | Dispara leituras simultâneas |
| `GET` | `/api/driver-status` | Status do `usbip-win2`, `hidscanner.inf` e PnP |

---

## 🛠️ Testes e Compilação

```bash
# Executar todos os testes unitários com race detector
go test -race -v ./...

# Cross-compile para Windows x64 (sem CGO)
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o dist/pos-hid-sim-windows-amd64.exe ./cmd/pos-hid-sim

# Compilar para macOS / Linux (ex.: para usar a ponte mcp-stdio)
go build -o dist/pos-hid-sim-darwin ./cmd/pos-hid-sim
```

---

## 📁 Estrutura do Projeto

```text
pos-hid-sim/
├── cmd/pos-hid-sim/
│   └── main.go                  # CLI (serve, driver-status, install-driver, attach, detach, mcp-stdio)
├── internal/
│   ├── hid/
│   │   ├── descriptors.go       # Descritores USB 2.0, HID Boot Keyboard e POS Barcode Scanner (0x8C/0x02)
│   │   ├── keymap.go            # Mapeamento ASCII -> USB HID Usage ID (reports de 8 bytes)
│   │   ├── pos_report.go        # Empacotador de reports HID POS (64 bytes, Report ID 0x02)
│   │   └── descriptors_test.go
│   ├── usbip/
│   │   ├── protocol.go          # Wire format USB/IP v1.1.1 (DEVLIST, IMPORT, SUBMIT, UNLINK)
│   │   ├── virtual_scanner.go   # Máquina de estados EP0 + filas de URBs IN / UNLINK por endpoint
│   │   ├── server.go            # Listener TCP (:3240) e disparo paralelo com barreira de largada
│   │   └── usbip_test.go
│   ├── winattach/
│   │   ├── manager.go           # Interface multiplataforma
│   │   ├── manager_windows.go   # Integração com usbip-win2, winget e Get-PnpDevice
│   │   └── manager_other.go     # Stub informativo para macOS/Linux
│   └── mcp/
│       ├── server.go            # Servidor HTTP unificado: MCP JSON-RPC 2.0 (/mcp) + REST (/api/*)
│       ├── stdio_bridge.go      # Ponte stdio -> HTTP remoto
│       └── server_test.go
├── go.mod
├── LICENSE
└── README.md
```

---

## 📄 Licença

Distribuído sob a licença **MIT**. Veja [LICENSE](LICENSE) para mais detalhes.

<div align="center">
Feito por <a href="https://github.com/matheusbrittod3v">Matheus Britto</a>
</div>
