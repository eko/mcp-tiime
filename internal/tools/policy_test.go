package tools

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func toolsOf(
	t *testing.T,
	session *mcp.ClientSession,
) map[string]*mcp.Tool {
	t.Helper()

	result, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)

	tools := make(map[string]*mcp.Tool, len(result.Tools))
	for _, tool := range result.Tools {
		tools[tool.Name] = tool
	}

	return tools
}

func TestReadOnlyMode(
	t *testing.T,
) {
	testCases := []struct {
		name        string
		readOnly    *mcp.ClientSession
		full        *mcp.ClientSession
		wantPresent []string
		wantAbsent  []string
	}{
		{
			name:        "client mode",
			readOnly:    connect(t, NewHandler(&fakeAPI{}, nil, 1, t.TempDir(), WithReadOnly(true))),
			full:        connect(t, NewHandler(&fakeAPI{}, nil, 1, t.TempDir())),
			wantPresent: []string{"list_invoices", "get_invoice", "download_invoice_pdf", "download_document", "export_revenue_book", "start_login", "complete_login"},
			wantAbsent: []string{
				"send_invoice", "send_quote", "send_invoice_reminder", "upload_document", "delete_document", "move_documents",
				"post_thread_message", "record_invoice_payment", "update_client", "annotate_bank_transactions",
			},
		},
		{
			name:        "expert mode",
			readOnly:    connectExpert(t, NewExpertHandler(&fakeExpertAPI{}, nil, 0, t.TempDir(), WithReadOnly(true))),
			full:        connectExpert(t, NewExpertHandler(&fakeExpertAPI{}, nil, 0, t.TempDir())),
			wantPresent: []string{"list_portfolio_companies", "download_vat_declaration", "start_login"},
			wantAbsent:  []string{"post_thread_message", "create_thread", "delete_task", "validate_movements", "request_receipts", "refresh_client_indicators"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			readOnly := toolsOf(t, testCase.readOnly)
			full := toolsOf(t, testCase.full)

			for _, name := range testCase.wantPresent {
				assert.Contains(t, readOnly, name)
			}
			for _, name := range testCase.wantAbsent {
				assert.Contains(t, full, name, "the test must name existing tools")
				assert.NotContains(t, readOnly, name)
			}

			// Every remaining tool is annotated read-only or explicitly allowed.
			for name, tool := range readOnly {
				annotated := tool.Annotations != nil && tool.Annotations.ReadOnlyHint
				assert.True(t, annotated || readOnlyExtras[name], "%s is not read-only", name)
			}
			// And every read-only tool of the full set is kept.
			for name, tool := range full {
				if tool.Annotations != nil && tool.Annotations.ReadOnlyHint {
					assert.Contains(t, readOnly, name)
				}
			}
		})
	}
}
