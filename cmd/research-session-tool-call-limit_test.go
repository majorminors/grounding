package cmd

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"

	"btr.mt/grounding/internal/tools"
)

func callResearchSessionTool(t *testing.T, handler tools.HandlerFunc) (*mcp.CallToolResult, string) {
	t.Helper()
	request := mcp.CallToolRequest{}
	request.Params.Name = "web_search"
	result, err := handler(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, content := range result.Content {
		text.WriteString(mcp.GetTextFromContent(content))
	}
	return result, text.String()
}

func TestResearchSessionStopsTheResearcherGracefullyAtItsToolCallLimit(t *testing.T) {
	ledgerFile := filepath.Join(t.TempDir(), "ledger.json")
	ledger := tools.NewResearchLedger(time.Now())
	toolRuns := 0
	handler := researchSessionToolHandler(ledger, ledgerFile, 2, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		toolRuns++
		return mcp.NewToolResultText("search results"), nil
	})

	if _, text := callResearchSessionTool(t, handler); text != "search results" {
		t.Errorf("the first call, well within the limit, should be the tool's alone: %q", text)
	}
	result, text := callResearchSessionTool(t, handler)
	if result.IsError || !strings.HasPrefix(text, "search results") ||
		!strings.Contains(text, "last tool call this run allows") || !strings.Contains(text, "Stop researching now: it reached its limit of 2 tool calls") ||
		!strings.Contains(text, "Write the backbrief from what you have") {
		t.Errorf("the last call allowed should run and then tell the researcher to stop: %q", text)
	}
	result, text = callResearchSessionTool(t, handler)
	if !result.IsError || !strings.Contains(text, "Not run.") || !strings.Contains(text, "Write the backbrief") {
		t.Errorf("a call past the limit should be refused with the stop: %q", text)
	}
	if toolRuns != 2 {
		t.Errorf("the tool ran %d times; a refused call must not run it", toolRuns)
	}

	written, err := tools.ReadResearchLedgerSnapshotFile(ledgerFile)
	if err != nil {
		t.Fatal(err)
	}
	if written.ToolCalls() != 2 || !written.ToolCallLimitReached() || written.ToolCallsRefusedAtTheLimit() != 1 {
		t.Errorf("the ledger file should show 2 calls, the limit reached and 1 refused: %d %v %d",
			written.ToolCalls(), written.ToolCallLimitReached(), written.ToolCallsRefusedAtTheLimit())
	}
}

func TestResearchSessionWithoutAToolCallLimitNeverRefuses(t *testing.T) {
	ledger := tools.NewResearchLedger(time.Now())
	handler := researchSessionToolHandler(ledger, filepath.Join(t.TempDir(), "ledger.json"), 0, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcp.NewToolResultText("ok"), nil
	})
	for call := 0; call < 50; call++ {
		if result, text := callResearchSessionTool(t, handler); result.IsError || text != "ok" {
			t.Fatalf("call %d: %q", call+1, text)
		}
	}
	if ledger.ToolCallLimitReached() || ledger.ToolCallsRefusedAtTheLimit() != 0 {
		t.Error("no bound, so nothing reached or refused")
	}
}
