package tools

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"mcp-tiime/internal/tiime"
)

type fakeAuth struct {
	challenges []*tiime.LoginChallenge
	codes      []string
}

func (f *fakeAuth) StartLogin(
	_ context.Context,
	_ string,
) (*tiime.LoginChallenge, error) {
	return f.next(), nil
}

func (f *fakeAuth) CompleteLogin(
	_ context.Context,
	code string,
) (*tiime.LoginChallenge, error) {
	f.codes = append(f.codes, code)
	return f.next(), nil
}

func (f *fakeAuth) next() *tiime.LoginChallenge {
	challenge := f.challenges[0]
	f.challenges = f.challenges[1:]
	return challenge
}

type workflowAPI struct {
	API
	matchings  []tiime.Matching
	setDocs    [][]int64
	categories []tiime.DocumentCategory
	uploadedTo int64
	updates    []tiime.DocumentUpdate
	moved      []int64
	movedTo    int64
}

func (w *workflowAPI) TransactionMatchings(
	_ context.Context,
	_ int64,
	_ int64,
) ([]tiime.Matching, error) {
	return w.matchings, nil
}

func (w *workflowAPI) SetTransactionDocuments(
	_ context.Context,
	_ int64,
	_ int64,
	documentIDs []int64,
) error {
	w.setDocs = append(w.setDocs, documentIDs)
	return nil
}

func (w *workflowAPI) DocumentCategories(
	_ context.Context,
	_ int64,
) ([]tiime.DocumentCategory, error) {
	return w.categories, nil
}

func (w *workflowAPI) UploadDocument(
	_ context.Context,
	_ int64,
	categoryID int64,
	filename string,
	_ []byte,
) (tiime.AccountingDocument, error) {
	w.uploadedTo = categoryID
	return tiime.AccountingDocument{ID: 42, Name: filename}, nil
}

func (w *workflowAPI) UpdateDocument(
	_ context.Context,
	_ int64,
	documentID int64,
	update tiime.DocumentUpdate,
) (tiime.AccountingDocument, error) {
	w.updates = append(w.updates, update)
	return tiime.AccountingDocument{ID: documentID}, nil
}

func (w *workflowAPI) MoveDocuments(
	_ context.Context,
	_ int64,
	documentIDs []int64,
	categoryID int64,
) error {
	w.moved = documentIDs
	w.movedTo = categoryID
	return nil
}

func (w *workflowAPI) AccountingDocument(
	_ context.Context,
	_ int64,
	documentID int64,
) (tiime.AccountingDocument, error) {
	return tiime.AccountingDocument{ID: documentID, Category: &tiime.DocumentCategory{ID: w.movedTo}}, nil
}

func call(
	t *testing.T,
	session *mcp.ClientSession,
	tool string,
	arguments map[string]any,
) *mcp.CallToolResult {
	t.Helper()

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
	require.NoError(t, err)

	return result
}

func TestLoginTools(
	t *testing.T,
) {
	sentAt := time.Date(2026, 10, 26, 21, 0, 0, 0, time.UTC)
	auth := &fakeAuth{challenges: []*tiime.LoginChallenge{
		{Method: "email", Message: "Code sent to v***@gmail.com", SentAt: sentAt},
		{Method: "email", Message: "Invalid code", SentAt: sentAt},
		nil,
	}}
	session := connect(t, NewHandler(&fakeAPI{}, auth, 1, t.TempDir()))

	testCases := []struct {
		name       string
		tool       string
		arguments  map[string]any
		wantStatus string
	}{
		{
			name:       "start asks for a code",
			tool:       "start_login",
			arguments:  map[string]any{},
			wantStatus: "code_required",
		},
		{
			name:       "wrong code asks again",
			tool:       "complete_login",
			arguments:  map[string]any{"code": "000000"},
			wantStatus: "code_required",
		},
		{
			name:       "right code logs in",
			tool:       "complete_login",
			arguments:  map[string]any{"code": "123456"},
			wantStatus: "logged_in",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := call(t, session, testCase.tool, testCase.arguments)

			require.False(t, result.IsError)
			output, ok := result.StructuredContent.(map[string]any)
			require.True(t, ok)
			assert.Equal(t, testCase.wantStatus, output["status"])
			if testCase.wantStatus == "code_required" {
				assert.Equal(t, "2026-10-26T21:00:00Z", output["sent_at"])
			}
		})
	}

	assert.Equal(t, []string{"000000", "123456"}, auth.codes)
}

func TestTransactionDocuments(
	t *testing.T,
) {
	testCases := []struct {
		name     string
		tool     string
		docs     []int64
		wantDocs []int64
	}{
		{
			name:     "link keeps existing documents and ignores invoices",
			tool:     "link_documents_to_transaction",
			docs:     []int64{2, 1},
			wantDocs: []int64{1, 2},
		},
		{
			name:     "unlink removes only the given documents",
			tool:     "unlink_documents_from_transaction",
			docs:     []int64{1},
			wantDocs: []int64{},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			api := &workflowAPI{matchings: []tiime.Matching{{ID: 1, Type: "receipt"}, {ID: 9, Type: "invoice"}}}
			session := connect(t, NewHandler(api, nil, 1, t.TempDir()))

			result := call(t, session, testCase.tool, map[string]any{"transaction_id": 5, "document_ids": testCase.docs})

			require.False(t, result.IsError)
			require.Len(t, api.setDocs, 1)
			assert.ElementsMatch(t, testCase.wantDocs, api.setDocs[0])
		})
	}
}

func TestMoveDocuments(
	t *testing.T,
) {
	testCases := []struct {
		name      string
		arguments map[string]any
		wantError string
		wantMoved []int64
	}{
		{
			name:      "moves to a known category",
			arguments: map[string]any{"document_ids": []int64{1, 2}, "category_id": 20},
			wantMoved: []int64{1, 2},
		},
		{
			name:      "rejects unknown categories",
			arguments: map[string]any{"document_ids": []int64{1}, "category_id": 99},
			wantError: "no document category 99",
		},
		{
			name:      "rejects categories without ID",
			arguments: map[string]any{"document_ids": []int64{1}, "category_id": 0},
			wantError: "no document category 0",
		},
		{
			name:      "rejects an empty list",
			arguments: map[string]any{"document_ids": []int64{}, "category_id": 20},
			wantError: "must hold 1 to",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			api := &workflowAPI{categories: []tiime.DocumentCategory{{ID: 0}, {ID: 10}, {ID: 20}}}
			session := connect(t, NewHandler(api, nil, 1, t.TempDir()))

			result := call(t, session, "move_documents", testCase.arguments)

			assert.Equal(t, testCase.wantError != "", result.IsError)
			if testCase.wantError != "" {
				text, ok := result.Content[0].(*mcp.TextContent)
				require.True(t, ok)
				assert.Contains(t, text.Text, testCase.wantError)
			}
			assert.Equal(t, testCase.wantMoved, api.moved)
		})
	}
}

func TestUploadDocument(
	t *testing.T,
) {
	base := t.TempDir()
	dir := filepath.Join(base, "receipts")
	require.NoError(t, os.Mkdir(dir, 0o700))
	file := filepath.Join(dir, "ticket.pdf")
	require.NoError(t, os.WriteFile(file, []byte("%PDF-1.7"), 0o600))
	photo := filepath.Join(dir, "ticket.heic")
	require.NoError(t, os.WriteFile(photo, []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00"), 0o600))
	secret := filepath.Join(base, "id_ed25519")
	require.NoError(t, os.WriteFile(secret, []byte("%PDF-1.7 pretending"), 0o600))
	text := filepath.Join(dir, ".env")
	require.NoError(t, os.WriteFile(text, []byte("TIIME_PASSWORD=secret"), 0o600))
	link := filepath.Join(dir, "link.pdf")
	require.NoError(t, os.Symlink(secret, link))

	testCases := []struct {
		name         string
		uploadDir    string
		arguments    map[string]any
		wantError    string
		wantCategory int64
		wantUpdates  int
	}{
		{
			name:         "defaults to receipts without metadata",
			arguments:    map[string]any{"file_path": file},
			wantCategory: 10,
		},
		{
			name:         "advanced expense with metadata",
			arguments:    map[string]any{"file_path": file, "category": "advanced_expense", "date": "2026-10-01", "amount": 12.5},
			wantCategory: 20,
			wantUpdates:  1,
		},
		{
			name:         "accepts HEIC photos",
			arguments:    map[string]any{"file_path": photo},
			wantCategory: 10,
		},
		{
			name:      "rejects relative paths",
			arguments: map[string]any{"file_path": "ticket.pdf"},
			wantError: "must be absolute",
		},
		{
			name:      "rejects unknown categories",
			arguments: map[string]any{"file_path": file, "category": "unknown"},
			wantError: "no document category",
		},
		{
			name:      "rejects files outside the upload directory",
			arguments: map[string]any{"file_path": secret},
			wantError: "outside the upload directory",
		},
		{
			name:      "rejects traversal out of the upload directory",
			arguments: map[string]any{"file_path": dir + "/../id_ed25519"},
			wantError: "outside the upload directory",
		},
		{
			name:      "rejects symbolic links leading outside",
			arguments: map[string]any{"file_path": link},
			wantError: "outside the upload directory",
		},
		{
			name:      "rejects files that are not PDF or images",
			arguments: map[string]any{"file_path": text},
			wantError: "not a PDF file or an image",
		},
		{
			name:      "rejects directories",
			arguments: map[string]any{"file_path": dir},
			wantError: "not a regular file",
		},
		{
			name:      "disabled without upload directory",
			uploadDir: "-",
			arguments: map[string]any{"file_path": file},
			wantError: "uploads are disabled",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			api := &workflowAPI{categories: []tiime.DocumentCategory{
				{ID: 10, Identifier: "receipt"},
				{ID: 20, Identifier: "advanced_expense"},
			}}
			uploadDir := dir
			if testCase.uploadDir == "-" {
				uploadDir = ""
			}
			session := connect(t, NewHandler(api, nil, 1, t.TempDir(), WithUploadDir(uploadDir)))

			result := call(t, session, "upload_document", testCase.arguments)

			if testCase.wantError != "" {
				require.True(t, result.IsError)
				assert.Contains(t, resultText(result), testCase.wantError)
			} else {
				require.False(t, result.IsError, resultText(result))
			}
			assert.Equal(t, testCase.wantCategory, api.uploadedTo)
			assert.Len(t, api.updates, testCase.wantUpdates)
		})
	}
}

func resultText(
	result *mcp.CallToolResult,
) string {
	var text string
	for _, content := range result.Content {
		if textContent, ok := content.(*mcp.TextContent); ok {
			text += textContent.Text
		}
	}

	return text
}

func TestCreateExpenseReportRequiresExpenses(
	t *testing.T,
) {
	session := connect(t, NewHandler(&workflowAPI{}, nil, 1, t.TempDir()))

	result := call(t, session, "create_expense_report", map[string]any{
		"name":         "Expenses November 2026",
		"date":         "2026-10-27",
		"document_ids": []int64{},
	})

	require.True(t, result.IsError)
	text, ok := result.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	assert.Contains(t, text.Text, "at least one expense")
}
