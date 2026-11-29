package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DarkonGH/aiChallenge10-agent/internal/tools"
)

func TestRouteNamesAreUniqueAndSanitized(t *testing.T) {
	m := &Manager{routes: map[string]Route{}}
	first := m.addRoute("a_b", "c")
	second := m.addRoute("a", "b_c")
	if first.Exposed != "mcp_a_b_c" {
		t.Fatalf("first = %q", first.Exposed)
	}
	if second.Exposed != "mcp_a_b_c_2" {
		t.Fatalf("second = %q", second.Exposed)
	}
	if route, ok := m.Route(second.Exposed); !ok || route.Server != "a" || route.Remote != "b_c" {
		t.Fatalf("route = %+v, ok = %v", route, ok)
	}

	got := sanitizeExportedName("mcp/странное имя!")
	if strings.ContainsAny(got, "/ !") || strings.ContainsRune(got, 'ю') {
		t.Fatalf("sanitizeExportedName = %q", got)
	}
	long := sanitizeExportedName(strings.Repeat("x", 100))
	if len(long) != 64 {
		t.Fatalf("long name length = %d", len(long))
	}
	if sanitizeExportedName("") != "mcp_tool" {
		t.Fatalf("empty name = %q", sanitizeExportedName(""))
	}
}

func TestRegisterSameRemoteNameOnDifferentServers(t *testing.T) {
	m := &Manager{
		routes: map[string]Route{},
		servers: []*Server{
			{
				Name: "notes",
				Config: ServerConfig{
					Name:     "notes",
					Schedule: []string{"read_file"},
				},
				Tools: []*sdk.Tool{
					{Name: "read_file", Description: "notes read"},
					{Name: "list_directory", Description: "notes list"},
				},
			},
			{
				Name: "docs",
				Config: ServerConfig{
					Name:     "docs",
					Schedule: []string{"read_file"},
				},
				Tools: []*sdk.Tool{
					{Name: "read_file", Description: "docs read"},
				},
			},
		},
	}
	reg := tools.NewToolRegistry(nil)
	if err := m.Register(reg); err != nil {
		t.Fatalf("Register: %v", err)
	}
	for _, name := range []string{"mcp_notes_read_file", "mcp_docs_read_file"} {
		meta, ok := reg.Meta(name)
		if !ok {
			t.Fatalf("%s not registered", name)
		}
		if meta.Remote != "read_file" || !meta.Repeatable {
			t.Fatalf("%s meta = %+v", name, meta)
		}
	}
	notes, _ := reg.Meta("mcp_notes_read_file")
	docs, _ := reg.Meta("mcp_docs_read_file")
	if notes.Server != "notes" || docs.Server != "docs" {
		t.Fatalf("routing mixed up: notes=%+v docs=%+v", notes, docs)
	}
}

func TestCallExposedUnknown(t *testing.T) {
	m := &Manager{routes: map[string]Route{}}
	if _, err := m.CallExposed(context.Background(), "nope", json.RawMessage(`{}`)); err == nil {
		t.Fatal("expected an unknown route error")
	}
}

func TestStatusReportAndJSON(t *testing.T) {
	m := &Manager{statuses: []Status{
		{Name: "notes", Tools: 2, Names: []string{"read_file", "list_directory"}},
		{Name: "broken", Err: errors.New("fork/exec ./bin/mcp-missing: no such file or directory")},
	}}
	report := m.StatusReport()
	if !strings.Contains(report, "- notes: подключён") || !strings.Contains(report, "- broken: недоступен") {
		t.Fatalf("report = %q", report)
	}
	lines := strings.Join(m.StatusLines(), "\n")
	if !strings.Contains(lines, "MCP broken: недоступен") {
		t.Fatalf("status lines = %q", lines)
	}

	var decoded struct {
		Servers []StatusView `json:"servers"`
	}
	if err := json.Unmarshal([]byte(m.StatusJSON()), &decoded); err != nil {
		t.Fatalf("StatusJSON: %v", err)
	}
	if len(decoded.Servers) != 2 {
		t.Fatalf("servers = %+v", decoded.Servers)
	}
	if decoded.Servers[0].Name != "notes" || !decoded.Servers[0].Connected {
		t.Fatalf("notes status = %+v", decoded.Servers[0])
	}
	if decoded.Servers[1].Name != "broken" || decoded.Servers[1].Connected || decoded.Servers[1].Error == "" {
		t.Fatalf("broken status = %+v", decoded.Servers[1])
	}
}

func TestStartOptionalServerFailureKeepsOthers(t *testing.T) {
	cfg := Config{Servers: []ServerConfig{
		{Name: "broken", Command: "./definitely-missing-mcp-server"},
		{
			Name:     "echo",
			Command:  os.Args[0],
			Args:     []string{"-test.run=TestMCPHelperProcess"},
			Env:      map[string]string{"GO_WANT_MCP_HELPER": "1"},
			Allow:    []string{"echo"},
			Approval: map[string]string{"echo": "allow"},
		},
	}}
	m, err := Start(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer m.Close()

	if len(m.Warnings()) != 1 || !strings.Contains(m.Warnings()[0], "broken") {
		t.Fatalf("warnings = %v", m.Warnings())
	}
	if len(m.statuses) != 2 || m.statuses[0].Name != "broken" || m.statuses[1].Name != "echo" {
		t.Fatalf("statuses = %+v", m.statuses)
	}
	if m.server("echo") == nil {
		t.Fatal("working server was not started")
	}
	if _, err := m.Call(context.Background(), "echo", "echo", json.RawMessage(`{"text":"ok"}`)); err != nil {
		t.Fatalf("Call echo: %v", err)
	}
}

func TestCloseIsIdempotent(t *testing.T) {
	cfg := Config{Servers: []ServerConfig{{
		Name:     "echo",
		Command:  os.Args[0],
		Args:     []string{"-test.run=TestMCPHelperProcess"},
		Env:      map[string]string{"GO_WANT_MCP_HELPER": "1"},
		Allow:    []string{"echo"},
		Approval: map[string]string{"echo": "allow"},
	}}}
	m, err := Start(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	m.Close()
	m.Close()
	if !m.closed.Load() {
		t.Fatal("manager is not marked closed")
	}
	for _, srv := range m.servers {
		if srv.Session != nil {
			t.Fatal("session was not cleared")
		}
	}
}
