package tools

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestMCPRoutingMetadataAndDuplicates(t *testing.T) {
	r := NewToolRegistry(nil)
	read := &Tool{
		Name:       "mcp_notes_read_file",
		Remote:     "read_file",
		Repeatable: true,
		Run: func(json.RawMessage) (string, error) {
			return "notes", nil
		},
	}
	if err := r.AddMCP("notes", read); err != nil {
		t.Fatalf("AddMCP: %v", err)
	}
	meta, ok := r.Meta("mcp_notes_read_file")
	if !ok {
		t.Fatal("tool not registered")
	}
	if meta.Source != "mcp" || meta.Server != "notes" || meta.Remote != "read_file" || !meta.Repeatable {
		t.Fatalf("meta = %+v", meta)
	}
	if !slices.Contains(r.RepeatableNames(), "mcp_notes_read_file") {
		t.Fatalf("repeatable names = %v", r.RepeatableNames())
	}

	if err := r.AddMCP("docs", &Tool{Name: "mcp_notes_read_file"}); err == nil {
		t.Fatal("duplicate tool name must be rejected")
	}
	if err := r.Add(&Tool{Name: "calc"}); err == nil {
		t.Fatal("local duplicate must be rejected")
	}
}

func TestRepeatableNamesHonoursVisibility(t *testing.T) {
	r := NewToolRegistry(nil)
	visible := false
	if err := r.Add(&Tool{
		Name:       "hidden_read",
		Repeatable: true,
		Visible:    func() bool { return visible },
	}); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(r.RepeatableNames(), "hidden_read") {
		t.Fatal("hidden tool must not be schedulable")
	}
	visible = true
	if !slices.Contains(r.RepeatableNames(), "hidden_read") {
		t.Fatal("visible repeatable tool must be schedulable")
	}
}

func TestMetaMissingTool(t *testing.T) {
	r := NewToolRegistry(nil)
	if _, ok := r.Meta("nope"); ok {
		t.Fatal("unexpected tool")
	}
}
