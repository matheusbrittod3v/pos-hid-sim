package mcp

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// RunStdioBridge lê requisições JSON-RPC 2.0 linha-a-linha do stdin, encaminha
// para o endpoint MCP HTTP remoto e devolve as respostas no stdout.
func RunStdioBridge(remoteURL string) error {
	remoteURL = strings.TrimSpace(remoteURL)
	if remoteURL == "" {
		return fmt.Errorf("URL MCP remota obrigatória (ex.: http://192.168.1.6:9470/mcp)")
	}
	client := &http.Client{Timeout: 60 * time.Second}
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		resp, err := client.Post(remoteURL, "application/json", bytes.NewReader(line))
		if err != nil {
			fmt.Fprintf(os.Stdout, `{"jsonrpc":"2.0","error":{"code":-32000,"message":%q}}`+"\n", err.Error())
			continue
		}
		body, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			fmt.Fprintf(os.Stdout, `{"jsonrpc":"2.0","error":{"code":-32000,"message":%q}}`+"\n", readErr.Error())
			continue
		}
		body = bytes.TrimSpace(body)
		if len(body) > 0 {
			_, _ = os.Stdout.Write(body)
			_, _ = os.Stdout.Write([]byte("\n"))
		}
	}
	return scanner.Err()
}
