package bifast

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"slices"
)

// participants.json is OCBC Business's BI-FAST participant list (General
// Info → BI-FAST Participant), BIC → bank name exactly as OCBC spells it.
// OCBC rejects a line whose bank name differs ("INVALID BENEFICIARY BANK
// INFORMATION"), even where its own templates spell it another way. Refresh
// the file from that page when a bank joins or is renamed.
//
//go:embed participants.json
var participantsJSON []byte

// Participant is a bank on OCBC's BI-FAST participant list, or OCBC itself.
type Participant struct {
	BIC  string `json:"bic"`
	Name string `json:"name"`
}

var (
	participantsByBIC map[string]string
	participantList   []Participant
)

func init() {
	var file struct {
		Participants map[string]string `json:"participants"`
	}
	if err := json.Unmarshal(participantsJSON, &file); err != nil {
		panic("bifast: parse participants.json: " + err.Error())
	}

	participantsByBIC = file.Participants
	// OCBC is not on its own BI-FAST list, but its accounts can be paid by
	// Internal Fund Transfer.
	participantsByBIC[OCBCBIC] = ocbcName
	for bic, name := range file.Participants {
		participantList = append(participantList, Participant{BIC: bic, Name: name})
	}
	slices.SortFunc(participantList, func(a, b Participant) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.BIC, b.BIC))
	})
}

// BankName returns the participant name of a BIC, and whether the BIC is on
// the list. OCBCBIC is on it, as "BANK OCBC NISP".
func BankName(bic string) (string, bool) {
	name, ok := participantsByBIC[bic]
	return name, ok
}

// Participants returns every bank a transfer can go to, ordered by name: the
// BI-FAST participants and OCBC itself (OCBCBIC), whose accounts are paid by
// Internal Fund Transfer, like OCBC UUS (OCBCSyariahBIC).
func Participants() []Participant {
	return slices.Clone(participantList)
}
