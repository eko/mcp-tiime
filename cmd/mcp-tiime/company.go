package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"

	"mcp-tiime/internal/config"
	"mcp-tiime/internal/tiime"
)

// company implements "mcp-tiime company": it picks the company used by the
// tools called without company_id.
func company(
	cfg config.Config,
	client *tiime.Client,
) error {
	if cfg.Mode == config.ModeExpert {
		return errors.New("the default company is picked from the command line in client mode only: set TIIME_COMPANY_ID in expert mode")
	}

	ctx := context.Background()
	companies, err := client.Companies(ctx)
	if err != nil {
		return fmt.Errorf(
			"listing Tiime companies: %w",
			err,
		)
	}

	return chooseDefaultCompany(ctx, newTerminalPrompter(), cfg, companies, true)
}

// chooseDefaultCompany asks which company the tools use by default and saves
// the answer. An empty answer removes the default when clearOnEmpty is set,
// and changes nothing otherwise.
func chooseDefaultCompany(
	ctx context.Context,
	prompter *terminalPrompter,
	cfg config.Config,
	companies []tiime.Company,
	clearOnEmpty bool,
) error {
	settings, err := config.LoadSettings(cfg.SettingsPath)
	if err != nil {
		return err
	}

	fmt.Fprintln(os.Stderr, "Companies of this account:")
	for i, candidate := range companies {
		marker := ""
		if candidate.ID == settings.CompanyID {
			marker = " (current default)"
		}
		fmt.Fprintf(os.Stderr, "  %d. %s (%d)%s\n", i+1, candidate.Name, candidate.ID, marker)
	}

	var chosen *tiime.Company
	for {
		answer, err := prompter.Prompt(ctx, "Default company (number or ID, empty for none)")
		if err != nil {
			return err
		}

		chosen, err = pickCompany(answer, companies)
		if err == nil {
			break
		}
		fmt.Fprintln(os.Stderr, err)
	}

	if chosen == nil {
		if !clearOnEmpty || settings.CompanyID == 0 {
			fmt.Fprintln(os.Stderr, "No default company: tools need a company_id. Run `mcp-tiime company` to pick one.")
			return nil
		}
		settings.CompanyID = 0
	} else {
		settings.CompanyID = chosen.ID
	}

	if err := config.SaveSettings(cfg.SettingsPath, settings); err != nil {
		return err
	}

	if chosen == nil {
		fmt.Fprintln(os.Stderr, "Default company removed.")
	} else {
		fmt.Fprintf(os.Stderr, "Default company: %s (%d). Saved to %s\n", chosen.Name, chosen.ID, cfg.SettingsPath)
	}
	if os.Getenv("TIIME_COMPANY_ID") != "" {
		fmt.Fprintln(os.Stderr, "TIIME_COMPANY_ID is set and takes precedence over this choice.")
	}

	return nil
}

// pickCompany reads an answer given as a position in the list or as a company
// ID. An empty answer picks no company.
func pickCompany(
	answer string,
	companies []tiime.Company,
) (*tiime.Company, error) {
	if answer == "" {
		return nil, nil
	}

	number, err := strconv.ParseInt(answer, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("%q is not a number", answer)
	}

	// Company IDs are far above the size of the list, so a position is never
	// mistaken for an ID. An exact ID still wins.
	for i := range companies {
		if companies[i].ID == number {
			return &companies[i], nil
		}
	}
	if number >= 1 && number <= int64(len(companies)) {
		return &companies[number-1], nil
	}

	return nil, fmt.Errorf("no company matches %q", answer)
}
