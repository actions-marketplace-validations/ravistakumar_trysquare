package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if args := os.Getenv("TRYSQUARE_TEST_RUN"); args != "" {
		os.Exit(run(strings.Fields(args), os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

func TestMCPStdoutIsOnlyJSON(t *testing.T) {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "TRYSQUARE_TEST_RUN=mcp")
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	io.WriteString(stdin, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`+"\n")
	io.WriteString(stdin, `{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}`+"\n")
	io.WriteString(stdin, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`+"\n")

	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	gotList := false
	deadline := time.After(20 * time.Second)
	for !gotList {
		select {
		case l, ok := <-lines:
			if !ok {
				t.Fatal("stdout closed before tools/list answered")
			}
			var msg struct {
				ID     int             `json:"id"`
				Result json.RawMessage `json:"result"`
			}
			if err := json.Unmarshal([]byte(l), &msg); err != nil {
				t.Fatalf("stdout line is not JSON: %q", l)
			}
			if msg.ID == 2 {
				gotList = strings.Contains(string(msg.Result), `"get_evidence"`)
				if !gotList {
					t.Fatalf("tools/list result %s", msg.Result)
				}
			}
		case <-deadline:
			t.Fatal("no tools/list answer")
		}
	}
	stdin.Close()
}
