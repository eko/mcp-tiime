package tiime

import (
	"errors"
	"fmt"
	"net/mail"
	"strings"
)

// ErrSendingDisabled is returned when an email is about to be sent while no
// recipient is allowed.
var ErrSendingDisabled = errors.New(
	"sending emails is disabled: set TIIME_ALLOWED_RECIPIENTS to the addresses or domains " +
		"Tiime may send invoices, quotes and reminders to (\"*\" allows any)",
)

// RecipientPolicy decides which addresses Tiime may email documents to. Its
// zero value allows no one.
type RecipientPolicy struct {
	any       bool
	addresses map[string]bool
	domains   map[string]bool
}

// ParseRecipientPolicy reads a comma separated list of entries. An entry is an
// email address (alice@example.com), a domain (example.com or @example.com),
// which does not cover its subdomains, or "*" to allow any recipient.
func ParseRecipientPolicy(
	list string,
) (RecipientPolicy, error) {
	policy := RecipientPolicy{addresses: map[string]bool{}, domains: map[string]bool{}}

	for _, entry := range strings.Split(list, ",") {
		entry = strings.ToLower(strings.TrimSpace(entry))
		switch {
		case entry == "":
			continue
		case entry == "*":
			policy.any = true
		case strings.HasPrefix(entry, "@"):
			domain := strings.TrimPrefix(entry, "@")
			if !validDomain(domain) {
				return RecipientPolicy{}, fmt.Errorf("invalid domain %q in TIIME_ALLOWED_RECIPIENTS", entry)
			}
			policy.domains[domain] = true
		case strings.Contains(entry, "@"):
			address, err := normalizeAddress(entry)
			if err != nil {
				return RecipientPolicy{}, fmt.Errorf("invalid address %q in TIIME_ALLOWED_RECIPIENTS: %w", entry, err)
			}
			policy.addresses[address] = true
		default:
			if !validDomain(entry) {
				return RecipientPolicy{}, fmt.Errorf("invalid domain %q in TIIME_ALLOWED_RECIPIENTS", entry)
			}
			policy.domains[entry] = true
		}
	}

	return policy, nil
}

// Check returns an error unless every recipient is allowed.
func (p RecipientPolicy) Check(
	recipients []string,
) error {
	if !p.any && len(p.addresses) == 0 && len(p.domains) == 0 {
		return ErrSendingDisabled
	}

	var refused []string
	for _, recipient := range recipients {
		if !p.allows(recipient) {
			refused = append(refused, recipient)
		}
	}
	if len(refused) > 0 {
		return fmt.Errorf(
			"recipients not allowed by TIIME_ALLOWED_RECIPIENTS: %s",
			strings.Join(refused, ", "),
		)
	}

	return nil
}

func (p RecipientPolicy) allows(
	recipient string,
) bool {
	address, err := normalizeAddress(recipient)
	if err != nil {
		// A value Tiime could interpret as several addresses, or as a
		// display name hiding another address, is never allowed.
		return false
	}
	if p.any {
		return true
	}
	if p.addresses[address] {
		return true
	}

	return p.domains[address[strings.LastIndex(address, "@")+1:]]
}

// normalizeAddress accepts a bare address only, lower cased.
func normalizeAddress(
	value string,
) (string, error) {
	value = strings.TrimSpace(value)
	parsed, err := mail.ParseAddress(value)
	if err != nil {
		return "", err
	}
	if parsed.Name != "" || parsed.Address != value {
		return "", fmt.Errorf("%q is not a bare email address", value)
	}

	address := strings.ToLower(parsed.Address)
	if !validDomain(address[strings.LastIndex(address, "@")+1:]) {
		return "", fmt.Errorf("%q has an invalid domain", value)
	}

	return address, nil
}

func validDomain(
	domain string,
) bool {
	if domain == "" || len(domain) > 253 || !strings.Contains(domain, ".") {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return false
			}
		}
	}

	return true
}
