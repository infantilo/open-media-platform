// mcp-check ist ein Prüfclient: er startet omp-mcp als Kindprozess, listet die Werkzeuge und ruft die lesenden auf.
// Aufruf: OMP_MCP_URL=… OMP_MCP_TOKEN_FILE=… mcp-check <pfad-zu-omp-mcp> [werkzeug [json-argumente]]
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: mcp-check <omp-mcp> [tool [json]]")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.Command(os.Args[1])
	cmd.Stderr = os.Stderr
	s, err := mcp.NewClient(&mcp.Implementation{Name: "mcp-check", Version: "1"}, nil).Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer s.Close()
	call := func(name, raw string) {
		var a map[string]any
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				fmt.Println(name, "Argumente:", err)
				return
			}
		}
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: a})
		if err != nil {
			fmt.Println(name, "FEHLER", err)
			return
		}
		text := ""
		if len(res.Content) > 0 {
			if tc, ok := res.Content[0].(*mcp.TextContent); ok {
				text = tc.Text
			}
		}
		if len(os.Args) < 3 && len(text) > 160 {
			text = text[:160] + "…"
		}
		fmt.Printf("%-24s isError=%-5v %s\n", name, res.IsError, text)
	}
	if len(os.Args) > 2 {
		raw := ""
		if len(os.Args) > 3 {
			raw = os.Args[3]
		}
		call(os.Args[2], raw)
		return
	}
	list, err := s.ListTools(ctx, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(len(list.Tools), "Werkzeuge")
	for _, t := range []string{"omp_list_nodes", "omp_list_instances", "omp_get_graph", "omp_list_workflows", "omp_list_alarms", "omp_list_hosts", "omp_explain_error", "omp_search_logs", "omp_proposal_status", "omp_action_status"} {
		call(t, "")
	}
}
