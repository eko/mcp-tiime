package tiime

import (
	"context"
	"fmt"
	"strconv"
)

// electronicTemplate is the invoice template of the electronic format, which
// Tiime sends through the e-invoicing platform (PDP) of the client.
const electronicTemplate = "e_invoice"

// defaultTemplate is used when an invoice leaves the electronic format and the
// company default is the electronic format too.
const defaultTemplate = "advanced"

// EInvoiceAddress is an address where a client receives electronic invoices.
type EInvoiceAddress struct {
	Type                 string  `json:"type"`
	AddressingIdentifier string  `json:"addressing_identifier"`
	Siren                string  `json:"siren,omitempty"`
	Siret                *string `json:"siret,omitempty"`
	PlatformRegistration string  `json:"platform_registration_number,omitempty"`
	EffectiveStartDate   string  `json:"effective_start_date,omitempty"`
}

// ClientEInvoiceAddresses lists the addresses where a client receives
// electronic invoices, from the national directory. It is empty when the
// client is not registered.
func (c *Client) ClientEInvoiceAddresses(
	ctx context.Context,
	companyID int64,
	clientID int64,
) ([]EInvoiceAddress, error) {
	var addresses []EInvoiceAddress
	path := "/invoice" + companyPath(companyID, "/clients/"+strconv.FormatInt(clientID, 10)+"/pdp_addresses")
	_, err := c.getJSON(ctx, path, nil, nil, &addresses)

	return addresses, err
}

// applyElectronicFormat switches an invoice payload to or from the electronic
// format, the way the web application does it:
//   - the template becomes e_invoice, the free header and footer are removed
//     (the seller details are printed from the company file instead);
//   - the client electronic address is its main address in the directory;
//   - every line gets an item name, which the format requires.
func (c *Client) applyElectronicFormat(
	ctx context.Context,
	companyID int64,
	payload map[string]any,
	draft InvoiceDraft,
) error {
	if draft.Electronic != nil {
		if *draft.Electronic {
			payload["template"] = electronicTemplate
			payload["header"] = ""
			payload["footer"] = nil
		} else if payload["template"] == electronicTemplate {
			if err := c.leaveElectronicFormat(ctx, companyID, payload); err != nil {
				return err
			}
		}
	}

	if payload["template"] != electronicTemplate {
		return nil
	}

	clientID := payloadClientID(payload)
	if clientID == 0 {
		return fmt.Errorf("the electronic format needs a client")
	}
	addresses, err := c.ClientEInvoiceAddresses(ctx, companyID, clientID)
	if err != nil {
		return fmt.Errorf(
			"loading the electronic addresses of client %d: %w",
			clientID,
			err,
		)
	}
	if len(addresses) == 0 {
		return fmt.Errorf("client %d is not registered to receive electronic invoices: set electronic to false to use the standard layout", clientID)
	}
	payload["client_pa_electronic_address"] = mainEInvoiceAddress(addresses)

	if siren, _ := payload["client_siren_or_siret"].(string); siren != "" {
		payload["client_siren_or_siret_enabled"] = true
	}

	setItemNames(payload)

	return nil
}

// leaveElectronicFormat restores the template, header and footer of the
// company invoicing settings.
func (c *Client) leaveElectronicFormat(
	ctx context.Context,
	companyID int64,
	payload map[string]any,
) error {
	var config struct {
		Template string `json:"template"`
		Header   any    `json:"header"`
		Footer   any    `json:"footer"`
	}
	if _, err := c.getJSON(ctx, "/invoice"+companyPath(companyID, "/invoicing_config"), nil, nil, &config); err != nil {
		return fmt.Errorf(
			"loading the invoicing settings: %w",
			err,
		)
	}

	template := config.Template
	if template == "" || template == electronicTemplate {
		template = defaultTemplate
	}
	payload["template"] = template
	payload["header"] = config.Header
	payload["footer"] = config.Footer
	payload["client_pa_electronic_address"] = nil

	return nil
}

func mainEInvoiceAddress(
	addresses []EInvoiceAddress,
) string {
	for _, address := range addresses {
		if address.Type == "main" {
			return address.AddressingIdentifier
		}
	}

	return addresses[0].AddressingIdentifier
}

// payloadClientID reads the client of an invoice payload, set either by
// applyClientSnapshot or copied from the invoice detail.
func payloadClientID(
	payload map[string]any,
) int64 {
	switch client := payload["client"].(type) {
	case idRef:
		return client.ID
	case map[string]any:
		if id, ok := client["id"].(float64); ok {
			return int64(id)
		}
	}

	return 0
}

// setItemNames gives each line without an item name its description, for
// lines built by invoiceLines and lines copied from the invoice detail.
func setItemNames(
	payload map[string]any,
) {
	setName := func(line map[string]any) {
		if name, _ := line["item_name"].(string); name != "" {
			return
		}
		if description, _ := line["description"].(string); description != "" {
			line["item_name"] = description
		}
	}

	switch lines := payload["lines"].(type) {
	case []map[string]any:
		for _, line := range lines {
			setName(line)
		}
	case []any:
		for _, item := range lines {
			if line, ok := item.(map[string]any); ok {
				setName(line)
			}
		}
	}
}

func emptyToNil(
	value string,
) any {
	if value == "" {
		return nil
	}

	return value
}
