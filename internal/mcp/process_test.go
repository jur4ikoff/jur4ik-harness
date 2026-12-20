package mcp

import (
	"bufio"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestServerProcessLifecycle(t *testing.T) {
	cfg := Config{Servers: map[string]ServerConfig{"echo": {Command: "cat"}}}
	manager, err := Start(context.Background(), cfg, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	p := manager.Servers["echo"]
	if _, err := io.WriteString(p.Stdin, "hello\n"); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(p.Stdout).ReadString('\n')
	if err != nil || line != "hello\n" {
		t.Fatalf("got %q: %v", line, err)
	}
	p.Close()
	select {
	case <-p.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("process did not stop")
	}
	if err := p.Err(); err != nil {
		t.Fatal(err)
	}
}
func TestStartFailureCleansUpAndConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"servers":{"bad":{"command":""}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadConfig(path); err == nil {
		t.Fatal("accepted empty command")
	}
	_, err := Start(context.Background(), Config{Servers: map[string]ServerConfig{"a": {Command: "cat"}, "b": {Command: "/missing-mcp-executable"}}}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "b") {
		t.Fatalf("expected start failure: %v", err)
	}
}
