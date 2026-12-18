package tools

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Option configures a Handler or an ExpertHandler.
type Option func(*settings)

// settings are the safeguards shared by the client and expert modes.
type settings struct {
	// readOnly registers only the tools that change nothing on Tiime.
	readOnly bool
	// uploadDir is the only directory upload_document reads from. Empty
	// disables uploads.
	uploadDir string
}

// WithReadOnly exposes only the tools that change nothing on Tiime: reads,
// downloads to the local download directory, and the login tools.
func WithReadOnly(
	readOnly bool,
) Option {
	return func(s *settings) {
		s.readOnly = readOnly
	}
}

// WithUploadDir sets the only directory upload_document may read files from.
func WithUploadDir(
	dir string,
) Option {
	return func(s *settings) {
		s.uploadDir = dir
	}
}

func newSettings(
	opts []Option,
) settings {
	var s settings
	for _, opt := range opts {
		opt(&s)
	}

	return s
}

// readOnlyExtras are the tools allowed in read-only mode without the read-only
// annotation: they write to the local download directory, not to Tiime, or open
// the session the other tools need.
var readOnlyExtras = map[string]bool{
	"start_login":              true,
	"complete_login":           true,
	"download_invoice_pdf":     true,
	"download_document":        true,
	"download_vat_declaration": true,
	"export_revenue_book":      true,
}

// toolSet registers tools on a server, leaving out the ones the settings
// forbid.
type toolSet struct {
	server   *mcp.Server
	readOnly bool
}

func newToolSet(
	server *mcp.Server,
	s settings,
) toolSet {
	return toolSet{server: server, readOnly: s.readOnly}
}

// allowed reports whether a tool is registered.
func (s toolSet) allowed(
	tool *mcp.Tool,
) bool {
	if !s.readOnly {
		return true
	}

	return readOnlyExtras[tool.Name] || (tool.Annotations != nil && tool.Annotations.ReadOnlyHint)
}

// addTool is mcp.AddTool, subject to the settings of the tool set.
func addTool[In, Out any](
	s toolSet,
	tool *mcp.Tool,
	handler mcp.ToolHandlerFor[In, Out],
) {
	if !s.allowed(tool) {
		return
	}

	mcp.AddTool(s.server, tool, handler)
}
