package tiime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// eInvoicingServer serves a draft invoice of client 9 and records the PATCH.
func eInvoicingServer(
	t *testing.T,
	invoice string,
	addresses string,
	patched *map[string]any,
) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /invoice/companies/42/invoices/7", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(invoice))
	})
	mux.HandleFunc("GET /invoice/companies/42/clients/9/pdp_addresses", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(addresses))
	})
	mux.HandleFunc("GET /invoice/companies/42/invoicing_config", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"template":"advanced","header":"ACME SAS\nSIRET 1","footer":""}`))
	})
	mux.HandleFunc("GET /invoice/invoicing_config/vat_types", func(w http.ResponseWriter, _ *http.Request) {
		require.NoError(t, json.NewEncoder(w).Encode(testVATTypes))
	})
	mux.HandleFunc("PATCH /invoice/companies/42/invoices/7", func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(patched))
		_, _ = w.Write([]byte(`{"id":7}`))
	})

	return httptest.NewServer(mux)
}

const (
	standardDraft = `{"id":7,"status":"draft","template":"advanced","header":"ACME SAS\nSIRET 1","footer":"",
		"client":{"id":9},"client_siren_or_siret":"12345678900015","client_siren_or_siret_enabled":false,
		"client_pa_electronic_address":null,"emission_date":"2026-12-07",
		"lines":[{"description":"Mission","item_name":null,"quantity":2,"unit_amount":500}]}`
	electronicDraft = `{"id":7,"status":"draft","template":"e_invoice","header":"","footer":null,
		"client":{"id":9},"client_siren_or_siret":"12345678900015","client_siren_or_siret_enabled":true,
		"client_pa_electronic_address":"123456789","emission_date":"2026-12-07",
		"lines":[{"description":"Mission","item_name":"Mission","quantity":2,"unit_amount":500}]}`
	registeredClient = `[{"type":"secondary","addressing_identifier":"123456789_ops"},
		{"type":"main","addressing_identifier":"123456789"}]`
)

func TestUpdateInvoiceDraftElectronicFormat(
	t *testing.T,
) {
	electronic, standard := true, false

	testCases := []struct {
		name      string
		invoice   string
		addresses string
		draft     InvoiceDraft
		want      map[string]any
		wantLine  map[string]any
		wantErr   string
	}{
		{
			name:      "switches a standard draft to the electronic format",
			invoice:   standardDraft,
			addresses: registeredClient,
			draft:     InvoiceDraft{Electronic: &electronic},
			want: map[string]any{
				"template": "e_invoice", "header": "", "footer": nil,
				"client_pa_electronic_address": "123456789", "client_siren_or_siret_enabled": true,
			},
			wantLine: map[string]any{"item_name": "Mission"},
		},
		{
			name:      "keeps the electronic format when lines are replaced",
			invoice:   electronicDraft,
			addresses: registeredClient,
			draft: InvoiceDraft{Lines: []InvoiceLine{
				{Description: "Consulting", Quantity: 3, UnitAmount: 400},
				{Description: "November 2026", ItemName: "Subscription", Quantity: 1, UnitAmount: 50},
			}},
			want:     map[string]any{"template": "e_invoice", "client_pa_electronic_address": "123456789"},
			wantLine: map[string]any{"item_name": "Consulting"},
		},
		{
			name:      "goes back to the standard layout of the company",
			invoice:   electronicDraft,
			addresses: registeredClient,
			draft:     InvoiceDraft{Electronic: &standard},
			want: map[string]any{
				"template": "advanced", "header": "ACME SAS\nSIRET 1", "footer": "",
				"client_pa_electronic_address": nil,
			},
		},
		{
			name:      "refuses a client that is not registered",
			invoice:   standardDraft,
			addresses: `[]`,
			draft:     InvoiceDraft{Electronic: &electronic},
			wantErr:   "client 9 is not registered to receive electronic invoices: set electronic to false to use the standard layout",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var patched map[string]any
			server := eInvoicingServer(t, testCase.invoice, testCase.addresses, &patched)
			defer server.Close()

			client := NewClient(server.URL, "1", &staticTokens{tokens: []string{"t"}}, server.Client())

			_, err := client.UpdateInvoiceDraft(context.Background(), 42, 7, testCase.draft)

			if testCase.wantErr != "" {
				require.EqualError(t, err, testCase.wantErr)
				assert.Nil(t, patched)

				return
			}
			require.NoError(t, err)
			for key, value := range testCase.want {
				assert.Equal(t, value, patched[key], key)
			}
			if testCase.wantLine != nil {
				lines, ok := patched["lines"].([]any)
				require.True(t, ok)
				first, ok := lines[0].(map[string]any)
				require.True(t, ok)
				for key, value := range testCase.wantLine {
					assert.Equal(t, value, first[key], key)
				}
			}
		})
	}
}

func TestUpdateInvoiceDraftKeepsItemNames(
	t *testing.T,
) {
	var patched map[string]any
	server := eInvoicingServer(t, electronicDraft, registeredClient, &patched)
	defer server.Close()

	client := NewClient(server.URL, "1", &staticTokens{tokens: []string{"t"}}, server.Client())

	_, err := client.UpdateInvoiceDraft(context.Background(), 42, 7, InvoiceDraft{Lines: []InvoiceLine{
		{Description: "November 2026", ItemName: "Subscription", Quantity: 1, UnitAmount: 50},
	}})

	require.NoError(t, err)
	lines, ok := patched["lines"].([]any)
	require.True(t, ok)
	line, ok := lines[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "Subscription", line["item_name"])
	assert.Equal(t, "November 2026", line["description"])
}

func TestUpdateInvoiceDraftDueDateMode(
	t *testing.T,
) {
	testCases := []struct {
		name     string
		dueDate  string
		wantMode string
	}{
		{name: "due on the emission date is payment on receipt", dueDate: "2026-12-07", wantMode: "emission_date"},
		{name: "a later due date", dueDate: "2027-01-06", wantMode: "due_date"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var patched map[string]any
			server := eInvoicingServer(t, standardDraft, registeredClient, &patched)
			defer server.Close()

			client := NewClient(server.URL, "1", &staticTokens{tokens: []string{"t"}}, server.Client())

			_, err := client.UpdateInvoiceDraft(context.Background(), 42, 7, InvoiceDraft{DueDate: testCase.dueDate})

			require.NoError(t, err)
			assert.Equal(t, testCase.wantMode, patched["due_date_mode"])
		})
	}
}

func TestSendInvoiceElectronic(
	t *testing.T,
) {
	testCases := []struct {
		name        string
		invoice     string
		wantQuery   string
		wantAddress any
		wantErr     string
	}{
		{
			name: "sends through the e-invoicing platform",
			invoice: `{"id":7,"status":"saved","client_id":9,"pdf_filename":"invoice-11.pdf","template":"e_invoice",
				"client_pa_electronic_address":"123456789"}`,
			wantQuery:   "email=false&pdp=true",
			wantAddress: "123456789",
		},
		{
			name:    "refuses an invoice in the standard layout",
			invoice: `{"id":7,"status":"saved","client_id":9,"pdf_filename":"invoice-11.pdf","template":"advanced"}`,
			wantErr: "the invoice does not use the electronic format: update the draft with electronic set to true first",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var posted map[string]any
			var query string
			mux := http.NewServeMux()
			mux.HandleFunc("GET /invoice/companies/42/invoices/7", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(testCase.invoice))
			})
			mux.HandleFunc("GET /users/me", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"id":1,"email":"me@example.com"}`))
			})
			mux.HandleFunc("GET /invoice/companies/42/clients/9", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"id":9,"email":"","invoicing_use_email":false}`))
			})
			mux.HandleFunc("GET /invoice/companies/42/clients/9/contacts", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`[]`))
			})
			mux.HandleFunc("GET /invoice/companies/42/countries/FR/invoicing_translations", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"invoice_mail_subject":"Your invoice","invoice_mail_body":"Dear customer"}`))
			})
			mux.HandleFunc("POST /invoice/companies/42/invoices/7/send", func(w http.ResponseWriter, r *http.Request) {
				query = r.URL.RawQuery
				require.NoError(t, json.NewDecoder(r.Body).Decode(&posted))
				_, _ = w.Write([]byte(`{"id":7}`))
			})
			server := httptest.NewServer(mux)
			defer server.Close()

			client := NewClient(server.URL, "1", &staticTokens{tokens: []string{"t"}}, server.Client())

			err := client.SendInvoice(context.Background(), 42, 7, Mail{Electronic: true})

			if testCase.wantErr != "" {
				require.EqualError(t, err, testCase.wantErr)
				assert.Nil(t, posted)

				return
			}
			require.NoError(t, err)
			assert.Equal(t, testCase.wantQuery, query)
			assert.Equal(t, testCase.wantAddress, posted["client_pa_electronic_address"])
			assert.Equal(t, false, posted["send_duplicate_by_mail"])
			assert.Equal(t, []any{}, posted["to"])
		})
	}
}
