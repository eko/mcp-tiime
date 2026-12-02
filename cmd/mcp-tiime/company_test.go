package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"mcp-tiime/internal/tiime"
)

func TestPickCompany(
	t *testing.T,
) {
	companies := []tiime.Company{{ID: 1001, Name: "First"}, {ID: 2002, Name: "Second"}}

	testCases := []struct {
		name    string
		answer  string
		wantID  int64
		wantErr string
	}{
		{name: "empty answer picks nothing"},
		{name: "position in the list", answer: "2", wantID: 2002},
		{name: "company ID", answer: "1001", wantID: 1001},
		{name: "position out of the list", answer: "3", wantErr: `no company matches "3"`},
		{name: "zero is not a position", answer: "0", wantErr: `no company matches "0"`},
		{name: "not a number", answer: "First", wantErr: `"First" is not a number`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			chosen, err := pickCompany(testCase.answer, companies)
			if testCase.wantErr != "" {
				require.ErrorContains(t, err, testCase.wantErr)
				return
			}
			require.NoError(t, err)

			if testCase.wantID == 0 {
				assert.Nil(t, chosen)
				return
			}
			require.NotNil(t, chosen)
			assert.Equal(t, testCase.wantID, chosen.ID)
		})
	}
}
