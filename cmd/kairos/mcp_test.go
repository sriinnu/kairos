package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/spf13/cobra"
)

func TestMCPRegisterUsesNumericLoopback(t *testing.T) {
	previous := mcpPort
	t.Cleanup(func() { mcpPort = previous })
	for port, want := range map[int]string{0: "http://127.0.0.1:8765/mcp", 9000: "http://127.0.0.1:9000/mcp"} {
		mcpPort = port
		var output bytes.Buffer
		cmd := &cobra.Command{}
		cmd.SetOut(&output)
		if err := mcpRegisterCmd.RunE(cmd, nil); err != nil {
			t.Fatal(err)
		}
		var config struct {
			MCPServers map[string]struct{ URL string }
		}
		if err := json.Unmarshal(output.Bytes(), &config); err != nil {
			t.Fatal(err)
		}
		if got := config.MCPServers["kairos"].URL; got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}
