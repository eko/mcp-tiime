package tools

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mcp-tiime/internal/tiime"
)

// maxUploadSize mirrors a reasonable limit for receipts and invoices.
const maxUploadSize = 20 << 20

// ListAccountingDocumentsInput filters documents.
type ListAccountingDocumentsInput struct {
	CompanyInput
	PageInput
	CategoryID int64  `json:"category_id,omitempty" jsonschema:"Only documents of this category, see list_document_categories"`
	Search     string `json:"search,omitempty" jsonschema:"Free text search"`
}

// DocumentInfoInput is the accounting information of a document.
type DocumentInfoInput struct {
	Date      string   `json:"date,omitempty" jsonschema:"Document date, YYYY-MM-DD"`
	Wording   string   `json:"wording,omitempty" jsonschema:"Wording, e.g. the supplier name"`
	Amount    *float64 `json:"amount,omitempty" jsonschema:"Amount including taxes"`
	VATAmount *float64 `json:"vat_amount,omitempty" jsonschema:"VAT amount"`
	Currency  string   `json:"currency,omitempty" jsonschema:"Currency code, defaults to EUR"`
	Comment   *string  `json:"comment,omitempty" jsonschema:"Comment on the document"`
}

// UploadDocumentInput describes a document to upload.
type UploadDocumentInput struct {
	CompanyInput
	DocumentInfoInput
	FilePath   string `json:"file_path" jsonschema:"Absolute path of the local file to upload (PDF, JPEG, PNG, GIF, WebP or HEIC), inside the upload directory set by TIIME_UPLOAD_DIR"`
	CategoryID int64  `json:"category_id,omitempty" jsonschema:"Target category ID, see list_document_categories. Takes precedence over category"`
	Category   string `json:"category,omitempty" jsonschema:"Target category identifier: receipt (default) for receipts, advanced_expense for expenses to be reimbursed in an expense report"`
}

// UpdateDocumentInput describes the changes on a document.
type UpdateDocumentInput struct {
	CompanyInput
	DocumentInfoInput
	ID int64 `json:"id" jsonschema:"Document ID"`
}

// MoveDocumentsInput selects documents and their new category.
type MoveDocumentsInput struct {
	CompanyInput
	DocumentIDs []int64 `json:"document_ids" jsonschema:"IDs of the documents to move, at most 100"`
	CategoryID  int64   `json:"category_id" jsonschema:"Target category ID, see list_document_categories"`
}

// MoveDocumentsOutput lists the moved documents, read back from Tiime.
type MoveDocumentsOutput struct {
	Documents []tiime.AccountingDocument `json:"documents"`
}

// DocumentCategoriesOutput lists categories.
type DocumentCategoriesOutput struct {
	Categories []tiime.DocumentCategory `json:"categories"`
}

// EInvoicesInput selects electronic invoices.
type EInvoicesInput struct {
	CompanyInput
	Limit int `json:"limit,omitempty" jsonschema:"Maximum number of e-invoices to return, defaults to 20"`
}

// EInvoicesOutput lists electronic invoices.
type EInvoicesOutput struct {
	EInvoices []tiime.AccountingDocument `json:"einvoices"`
	// Scanned is the number of recent documents searched.
	Scanned int `json:"scanned"`
}

// DownloadOutput reports where a document was saved.
type DownloadOutput struct {
	Path  string `json:"path"`
	Bytes int    `json:"bytes"`
}

// DeleteOutput confirms a deletion.
type DeleteOutput struct {
	Deleted int64 `json:"deleted"`
}

func registerDocuments(
	server toolSet,
	h *Handler,
) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	destructive := true

	addTool(server, &mcp.Tool{
		Name:        "list_document_categories",
		Description: "List the categories of the documents space (receipts, advanced expenses, expense reports...).",
		Annotations: readOnly,
	}, h.ListDocumentCategories)

	addTool(server, &mcp.Tool{
		Name:        "list_documents",
		Description: "List the documents of the documents space, most recently added first, with their date, wording, amount, VAT and number of linked transactions or expense reports.",
		Annotations: readOnly,
	}, h.ListDocuments)

	addTool(server, &mcp.Tool{
		Name: "list_einvoices",
		Description: "List the electronic invoices received through the Tiime e-invoicing platform (PDP), most recent first, " +
			"with their type (invoice, self-billed invoice, credit note), payment status and remaining amount to pay.",
		Annotations: readOnly,
	}, h.ListEInvoices)

	addTool(server, &mcp.Tool{
		Name:        "download_document",
		Description: "Download the file of a document from the documents space to the local download directory and return its path.",
		Annotations: &mcp.ToolAnnotations{IdempotentHint: true},
	}, h.DownloadDocument)

	addTool(server, &mcp.Tool{
		Name: "upload_document",
		Description: "Upload a local file (receipt, invoice...) to the Tiime documents space and optionally set its date, wording, amount and VAT. " +
			"Use category advanced_expense for expenses to include in an expense report.",
	}, h.UploadDocument)

	addTool(server, &mcp.Tool{
		Name:        "update_document",
		Description: "Set the date, wording, amount, VAT or comment of a document. Omitted fields are left unchanged.",
		Annotations: &mcp.ToolAnnotations{IdempotentHint: true},
	}, h.UpdateDocument)

	addTool(server, &mcp.Tool{
		Name: "move_documents",
		Description: "Move documents to another category of the documents space, e.g. sales invoices received by email from receipts to external_invoice. " +
			"Returns the documents read back from Tiime with their category and number of linked transactions.",
		Annotations: &mcp.ToolAnnotations{IdempotentHint: true},
	}, h.MoveDocuments)

	addTool(server, &mcp.Tool{
		Name:        "delete_document",
		Description: "Delete a document from the Tiime documents space.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive},
	}, h.DeleteDocument)
}

// ListDocumentCategories implements the list_document_categories tool.
func (h *Handler) ListDocumentCategories(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in CompanyInput,
) (*mcp.CallToolResult, DocumentCategoriesOutput, error) {
	companyID, err := h.resolveCompany(ctx, in.CompanyID)
	if err != nil {
		return nil, DocumentCategoriesOutput{}, err
	}

	categories, err := h.api.DocumentCategories(ctx, companyID)

	return nil, DocumentCategoriesOutput{Categories: categories}, err
}

// ListDocuments implements the list_documents tool.
func (h *Handler) ListDocuments(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in ListAccountingDocumentsInput,
) (*mcp.CallToolResult, tiime.Page[tiime.AccountingDocument], error) {
	companyID, err := h.resolveCompany(ctx, in.CompanyID)
	if err != nil {
		return nil, tiime.Page[tiime.AccountingDocument]{}, err
	}

	filter := tiime.AccountingDocumentFilter{CategoryID: in.CategoryID, Search: in.Search}
	page, err := h.api.AccountingDocuments(ctx, companyID, filter, in.window())

	return nil, page, err
}

// UploadDocument implements the upload_document tool.
func (h *Handler) UploadDocument(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in UploadDocumentInput,
) (*mcp.CallToolResult, tiime.AccountingDocument, error) {
	companyID, err := h.resolveCompany(ctx, in.CompanyID)
	if err != nil {
		return nil, tiime.AccountingDocument{}, err
	}

	content, err := readUpload(h.uploadDir, in.FilePath)
	if err != nil {
		return nil, tiime.AccountingDocument{}, err
	}

	categoryID, err := h.resolveCategory(ctx, companyID, in.CategoryID, in.Category)
	if err != nil {
		return nil, tiime.AccountingDocument{}, err
	}

	document, err := h.api.UploadDocument(ctx, companyID, categoryID, filepath.Base(in.FilePath), content)
	if err != nil {
		return nil, tiime.AccountingDocument{}, err
	}

	update := in.update()
	if update == (tiime.DocumentUpdate{Currency: update.Currency}) {
		return nil, summarized(document), nil
	}

	updated, err := h.api.UpdateDocument(ctx, companyID, document.ID, update)
	if err != nil {
		return nil, tiime.AccountingDocument{}, fmt.Errorf(
			"document %d uploaded but its information could not be set: %w",
			document.ID,
			err,
		)
	}

	return nil, summarized(updated), nil
}

// UpdateDocument implements the update_document tool.
func (h *Handler) UpdateDocument(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in UpdateDocumentInput,
) (*mcp.CallToolResult, tiime.AccountingDocument, error) {
	companyID, err := h.resolveCompany(ctx, in.CompanyID)
	if err != nil {
		return nil, tiime.AccountingDocument{}, err
	}

	document, err := h.api.UpdateDocument(ctx, companyID, in.ID, in.update())

	return nil, summarized(document), err
}

// summarized replaces the raw metadata of a document by its accounting fields.
func summarized(
	document tiime.AccountingDocument,
) tiime.AccountingDocument {
	document.Summarize()
	document.Metadata = nil

	return document
}

// MoveDocuments implements the move_documents tool.
func (h *Handler) MoveDocuments(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in MoveDocumentsInput,
) (*mcp.CallToolResult, MoveDocumentsOutput, error) {
	if len(in.DocumentIDs) == 0 || len(in.DocumentIDs) > maxLimit {
		return nil, MoveDocumentsOutput{}, fmt.Errorf("document_ids must hold 1 to %d IDs, got %d", maxLimit, len(in.DocumentIDs))
	}

	companyID, err := h.resolveCompany(ctx, in.CompanyID)
	if err != nil {
		return nil, MoveDocumentsOutput{}, err
	}

	categories, err := h.api.DocumentCategories(ctx, companyID)
	if err != nil {
		return nil, MoveDocumentsOutput{}, err
	}
	known := slices.ContainsFunc(categories, func(category tiime.DocumentCategory) bool {
		// Categories the company has never used come with ID 0.
		return category.ID != 0 && category.ID == in.CategoryID
	})
	if !known {
		return nil, MoveDocumentsOutput{}, fmt.Errorf("no document category %d, see list_document_categories", in.CategoryID)
	}

	if err := h.api.MoveDocuments(ctx, companyID, in.DocumentIDs, in.CategoryID); err != nil {
		return nil, MoveDocumentsOutput{}, err
	}

	output := MoveDocumentsOutput{Documents: make([]tiime.AccountingDocument, 0, len(in.DocumentIDs))}
	for _, id := range in.DocumentIDs {
		document, err := h.api.AccountingDocument(ctx, companyID, id)
		if err != nil {
			return nil, MoveDocumentsOutput{}, fmt.Errorf(
				"documents moved but document %d could not be read back: %w",
				id,
				err,
			)
		}
		output.Documents = append(output.Documents, summarized(document))
	}

	return nil, output, nil
}

// DeleteDocument implements the delete_document tool.
func (h *Handler) DeleteDocument(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in GetByIDInput,
) (*mcp.CallToolResult, DeleteOutput, error) {
	companyID, err := h.resolveCompany(ctx, in.CompanyID)
	if err != nil {
		return nil, DeleteOutput{}, err
	}

	if err := h.api.DeleteDocument(ctx, companyID, in.ID); err != nil {
		return nil, DeleteOutput{}, err
	}

	return nil, DeleteOutput{Deleted: in.ID}, nil
}

// maxEInvoiceScan bounds the documents searched for e-invoices, as Tiime
// offers no server side filter for them.
const maxEInvoiceScan = 500

// ListEInvoices implements the list_einvoices tool.
func (h *Handler) ListEInvoices(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in EInvoicesInput,
) (*mcp.CallToolResult, EInvoicesOutput, error) {
	companyID, err := h.resolveCompany(ctx, in.CompanyID)
	if err != nil {
		return nil, EInvoicesOutput{}, err
	}

	limit := in.Limit
	if limit <= 0 {
		limit = 20
	}

	output := EInvoicesOutput{EInvoices: []tiime.AccountingDocument{}}
	for output.Scanned < maxEInvoiceScan && len(output.EInvoices) < limit {
		page, err := h.api.AccountingDocuments(ctx, companyID, tiime.AccountingDocumentFilter{}, tiime.Range{Offset: output.Scanned, Limit: maxLimit})
		if err != nil {
			return nil, EInvoicesOutput{}, err
		}
		output.Scanned += len(page.Items)

		for _, document := range page.Items {
			if document.IsPDP && len(output.EInvoices) < limit {
				output.EInvoices = append(output.EInvoices, document)
			}
		}
		if !page.HasMore || len(page.Items) == 0 {
			break
		}
	}

	return nil, output, nil
}

// DownloadDocument implements the download_document tool.
func (h *Handler) DownloadDocument(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in GetByIDInput,
) (*mcp.CallToolResult, DownloadOutput, error) {
	companyID, err := h.resolveCompany(ctx, in.CompanyID)
	if err != nil {
		return nil, DownloadOutput{}, err
	}

	content, filename, err := h.api.DownloadDocument(ctx, companyID, in.ID)
	if err != nil {
		return nil, DownloadOutput{}, err
	}

	path, err := h.save(fmt.Sprintf("tiime-document-%d-%s", in.ID, safeName(filename)), content)
	if err != nil {
		return nil, DownloadOutput{}, err
	}

	return nil, DownloadOutput{Path: path, Bytes: len(content)}, nil
}

// resolveCategory returns categoryID when set, or the ID of the category with
// the given identifier, "receipt" by default.
func (h *Handler) resolveCategory(
	ctx context.Context,
	companyID int64,
	categoryID int64,
	identifier string,
) (int64, error) {
	if categoryID != 0 {
		return categoryID, nil
	}
	if identifier == "" {
		identifier = "receipt"
	}

	categories, err := h.api.DocumentCategories(ctx, companyID)
	if err != nil {
		return 0, err
	}

	for _, category := range categories {
		if category.Identifier == identifier {
			return category.ID, nil
		}
	}

	return 0, fmt.Errorf("no document category with identifier %q, see list_document_categories", identifier)
}

func (in DocumentInfoInput) update() tiime.DocumentUpdate {
	return tiime.DocumentUpdate{
		Date:      in.Date,
		Wording:   in.Wording,
		Amount:    in.Amount,
		VATAmount: in.VATAmount,
		Currency:  in.Currency,
		Comment:   in.Comment,
	}
}

// safeName keeps the base name of a file name given by Tiime, so it cannot
// escape the download directory.
func safeName(
	filename string,
) string {
	name := filepath.Base(filepath.Clean("/" + filename))
	if name == "/" || name == "." {
		return "file"
	}

	return name
}

// readUpload reads a receipt or an invoice to upload. Only PDF files and
// images inside dir are accepted, so an agent cannot be steered into sending
// arbitrary local files (keys, tokens, configuration) to Tiime.
func readUpload(
	dir string,
	path string,
) ([]byte, error) {
	if dir == "" {
		return nil, errors.New("uploads are disabled: set TIIME_UPLOAD_DIR to the directory holding the files to upload")
	}
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("file_path must be absolute, got %q", path)
	}

	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf(
			"resolving the upload directory: %w",
			err,
		)
	}

	// Checked before touching the file, so paths outside the directory are
	// not even probed.
	path = filepath.Clean(path)
	outside := fmt.Errorf("%s is outside the upload directory %s (TIIME_UPLOAD_DIR)", path, root)
	if !within(root, path) && !within(realRoot, path) {
		return nil, outside
	}

	// Symbolic links are followed, then checked again.
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if !within(realRoot, realPath) {
		return nil, outside
	}

	file, err := os.Open(realPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	if info.Size() > maxUploadSize {
		return nil, fmt.Errorf("%s is larger than %d MB", path, maxUploadSize>>20)
	}

	content, err := io.ReadAll(io.LimitReader(file, maxUploadSize+1))
	if err != nil {
		return nil, err
	}
	if len(content) > maxUploadSize {
		return nil, fmt.Errorf("%s is larger than %d MB", path, maxUploadSize>>20)
	}
	if !uploadable(content) {
		return nil, fmt.Errorf("%s is not a PDF file or an image (JPEG, PNG, GIF, WebP, HEIC)", path)
	}

	return content, nil
}

// within reports whether path is root or lies below it.
func within(
	root string,
	path string,
) bool {
	rel, err := filepath.Rel(root, path)

	return err == nil && filepath.IsLocal(rel)
}

// uploadableTypes are the content types, sniffed from the first bytes, that
// Tiime accepts as receipts and invoices.
var uploadableTypes = map[string]bool{
	"application/pdf": true,
	"image/jpeg":      true,
	"image/png":       true,
	"image/gif":       true,
	"image/webp":      true,
}

// heifBrands are the ISO BMFF brands of HEIC/HEIF photos, which
// http.DetectContentType does not know.
var heifBrands = map[string]bool{
	"heic": true, "heix": true, "hevc": true, "hevx": true, "mif1": true, "msf1": true,
}

func uploadable(
	content []byte,
) bool {
	if uploadableTypes[http.DetectContentType(content)] {
		return true
	}

	return len(content) >= 12 && string(content[4:8]) == "ftyp" && heifBrands[string(content[8:12])]
}
