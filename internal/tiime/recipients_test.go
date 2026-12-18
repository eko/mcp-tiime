package tiime

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRecipientPolicy(
	t *testing.T,
) {
	testCases := []struct {
		name       string
		list       string
		recipients []string
		wantErr    string
	}{
		{name: "empty list refuses everything", list: "", recipients: []string{"a@acme.test"}, wantErr: "disabled"},
		{name: "star allows any bare address", list: "*", recipients: []string{"a@anything.test"}},
		{name: "star still refuses a display name", list: "*", recipients: []string{"Bob <bob@evil.test>"}, wantErr: "not allowed"},
		{name: "exact address", list: "alice@acme.test", recipients: []string{"Alice@ACME.test"}},
		{name: "other address of an allowed one", list: "alice@acme.test", recipients: []string{"bob@acme.test"}, wantErr: "bob@acme.test"},
		{name: "domain", list: "acme.test", recipients: []string{"bob@acme.test"}},
		{name: "domain with at sign", list: "@acme.test", recipients: []string{"bob@acme.test"}},
		{name: "domain does not cover subdomains", list: "acme.test", recipients: []string{"bob@mail.acme.test"}, wantErr: "not allowed"},
		{name: "look-alike suffix", list: "acme.test", recipients: []string{"bob@evilacme.test"}, wantErr: "not allowed"},
		{name: "several addresses in one value", list: "acme.test", recipients: []string{"a@acme.test,b@evil.test"}, wantErr: "not allowed"},
		{name: "mixed list", list: " a@one.test , two.test ", recipients: []string{"a@one.test", "z@two.test"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			policy, err := ParseRecipientPolicy(testCase.list)
			require.NoError(t, err)

			err = policy.Check(testCase.recipients)
			if testCase.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			assert.ErrorContains(t, err, testCase.wantErr)
		})
	}
}

func TestParseRecipientPolicyRejectsInvalidEntries(
	t *testing.T,
) {
	for _, list := range []string{"not a domain", "@", "a@", "localhost", "Bob <bob@acme.test>"} {
		_, err := ParseRecipientPolicy(list)
		assert.Error(t, err, list)
	}
}
