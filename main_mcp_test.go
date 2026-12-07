package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"sonara/internal/storage"
)

func TestMCPBinaryStdio(t *testing.T) {
	if testing.Short() {
		t.Skip("build integration binary")
	}
	temp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(temp, "sonara"), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := storage.OpenAt(filepath.Join(temp, "sonara", "sonara.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	binary := filepath.Join(temp, "sonara-bin")
	build := exec.Command("go", "build", "-o", binary, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, output)
	}
	command := exec.Command(binary, "mcp")
	command.Env = append(os.Environ(), "XDG_CONFIG_HOME="+temp)
	ctx := context.Background()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, &mcp.CommandTransport{Command: command}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 11 {
		t.Fatalf("tools: %+v %v", tools, err)
	}
	prompts, err := session.ListPrompts(ctx, nil)
	if err != nil || len(prompts.Prompts) != 4 {
		t.Fatalf("prompts: %+v %v", prompts, err)
	}
}
