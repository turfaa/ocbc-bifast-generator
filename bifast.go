// Package bifast writes OCBC Business "Non Bulk File Upload" files of
// transfers to account numbers in Indonesia, e.g. to pay salaries or suppliers
// from an OCBC Indonesia account: BI-FAST (FAST01) to other banks, and
// Internal Fund Transfer (IFT) to other OCBC accounts, which OCBC does not
// accept as BI-FAST.
//
// The layout was reverse-engineered from OCBC's NonBulk Fund Transfer
// converter macro and verified by uploads to OCBC Business: every line is a
// 7709-character fixed-width record, CRLF-terminated, ASCII only, with no
// header or trailer. The golden test pins the bytes.
//
// It knows nothing of where the transfers come from: callers build Transfers
// and ask for the file.
package bifast

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// LineLength is the length of every line, without its CRLF.
const LineLength = 7709

// tlvStart is the 0-based offset of the TLV block (position 1710).
const tlvStart = 1709

// ErrNotConfigured is returned when the OCBC transfer settings are not set.
var ErrNotConfigured = errors.New("pengaturan transfer OCBC belum diisi")

// Jakarta is Asia/Jakarta (WIB, UTC+7, no daylight saving). The value date is
// the day in Jakarta, whatever the server's time zone.
var Jakarta = time.FixedZone("WIB", 7*60*60)

// Config holds the OCBC Business settings every line carries. None of them is
// a secret, but they identify the company's bank account, so they come from
// config, not from code.
type Config struct {
	// OrgID is the OCBC Business organisation ID.
	OrgID string `mapstructure:"org_id"`
	// DebitAccountNo is the OCBC account the transfers are paid from.
	DebitAccountNo string `mapstructure:"debit_account_no"`
	// SenderName is shown to the beneficiary, at most 35 characters.
	SenderName string `mapstructure:"sender_name"`
	// PurposeCode is the BI-FAST purpose: 01 Investment, 02 Transfer of
	// Wealth, 03 Purchase, 99 Others.
	PurposeCode string `mapstructure:"purpose_code"`
	// NotifySenderEmail, when set, is emailed by OCBC when a transfer
	// completes, is rejected or is suspected.
	NotifySenderEmail string `mapstructure:"notify_sender_email"`
}

// Configured reports whether the settings every line needs are set. Files are
// refused until they are.
func (c Config) Configured() bool {
	for _, v := range []string{c.OrgID, c.DebitAccountNo, c.SenderName, c.PurposeCode} {
		if strings.TrimSpace(v) == "" {
			return false
		}
	}

	return true
}

var (
	digitsRe = regexp.MustCompile(`^[0-9]+$`)
	emailRe  = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)
)

var purposeCodes = map[string]bool{"01": true, "02": true, "03": true, "99": true}

// Validate checks the formats of configured settings.
func (c Config) Validate() error {
	var problems []string

	if org := sanitize(c.OrgID); org == "" || len(org) > 30 {
		problems = append(problems, "org_id must have 1 to 30 letters or digits")
	}
	if !digitsRe.MatchString(c.DebitAccountNo) || len(c.DebitAccountNo) > 19 {
		problems = append(problems, "debit_account_no must be 1 to 19 digits")
	}
	if name := sanitize(c.SenderName); name == "" || len(name) > 35 {
		problems = append(problems, "sender_name must have 1 to 35 letters or digits")
	}
	if !purposeCodes[c.PurposeCode] {
		problems = append(problems, "purpose_code must be 01, 02, 03 or 99")
	}
	if c.NotifySenderEmail != "" && !ValidEmail(c.NotifySenderEmail) {
		problems = append(problems, "notify_sender_email is not a valid email address of at most 100 characters")
	}

	if len(problems) > 0 {
		return fmt.Errorf("bank_transfer: %s", strings.Join(problems, "; "))
	}

	return nil
}

// Transfer is one transfer to an account number: BI-FAST, or an Internal Fund
// Transfer when the bank is OCBC (see IsInHouse).
type Transfer struct {
	// CustomerRef identifies the transfer to OCBC, which rejects one it has
	// already seen (DoubleCheck_CustRefNo). At most 20 characters.
	CustomerRef string
	// BankBIC is the beneficiary bank's BIC, which must be in Participants.
	BankBIC string
	// AccountNumber is the beneficiary account: digits, at most 19.
	AccountNumber string
	// AccountName is the beneficiary's name on the account.
	AccountName string
	// Amount is a positive whole number of rupiah.
	Amount decimal.Decimal
	// Remarks is shown on the transfer, e.g. "GAJI OKTOBER 2026". It is
	// written as SanitizeText returns it, cut to RemarksLength characters.
	Remarks string
	// NotifyEmail, when set, is the beneficiary's address, which OCBC emails
	// about the transfer. It must be a ValidEmail.
	NotifyEmail string
}

// MaxEmailLength is the width of the notification address fields.
const MaxEmailLength = 100

// ValidEmail reports whether an address can be written to a file, as
// Config.NotifySenderEmail or Transfer.NotifyEmail.
func ValidEmail(email string) bool {
	return len(email) <= MaxEmailLength && emailRe.MatchString(email)
}

// RemarksLength is the width of the Remarks field.
const RemarksLength = 100

// OCBCBIC is OCBC Indonesia's own BIC. It is not on the BI-FAST participant
// list, but Participants includes it, so OCBC accounts can be chosen.
const OCBCBIC = "NISPIDJA"

// OCBCSyariahBIC is OCBC's sharia unit (OCBC UUS), on the BI-FAST participant
// list as "OCBC UUS". Its accounts are held by OCBC too.
const OCBCSyariahBIC = "SYONIDJ1"

// ocbcName is how Participants names OCBCBIC.
const ocbcName = "BANK OCBC NISP"

// IsInHouse reports whether an account at the bank is held by OCBC, the
// paying bank. OCBC refuses BI-FAST to its own accounts, so Line writes these
// as Internal Fund Transfers (IFT).
func IsInHouse(bic string) bool {
	return bic == OCBCBIC || bic == OCBCSyariahBIC
}

// MaxAmount is the largest amount of one BI-FAST transfer: Rp 250.000.000.
// It does not apply to Internal Fund Transfers.
var MaxAmount = decimal.NewFromInt(250_000_000)

// maxAmountField is the largest amount the 18-character amount field holds.
var maxAmountField = decimal.RequireFromString("999999999999999")

// Line returns the line of one transfer, without its CRLF.
func Line(cfg Config, valueDate time.Time, t Transfer) (string, error) {
	if !cfg.Configured() {
		return "", ErrNotConfigured
	}
	if err := cfg.Validate(); err != nil {
		return "", err
	}

	if t.CustomerRef == "" || len(t.CustomerRef) > 20 || sanitize(t.CustomerRef) != t.CustomerRef {
		return "", fmt.Errorf("customer ref %q must be 1 to 20 upper-case letters, digits or - . , / '", t.CustomerRef)
	}
	if !digitsRe.MatchString(t.AccountNumber) || len(t.AccountNumber) > 19 {
		return "", fmt.Errorf("%s: account number must be 1 to 19 digits", t.CustomerRef)
	}
	if sanitize(t.AccountName) == "" {
		return "", fmt.Errorf("%s: account name is empty", t.CustomerRef)
	}
	if t.NotifyEmail != "" && !ValidEmail(t.NotifyEmail) {
		return "", fmt.Errorf("%s: notify email is not a valid email address of at most %d characters", t.CustomerRef, MaxEmailLength)
	}
	bankName, ok := BankName(t.BankBIC)
	if !ok {
		return "", fmt.Errorf("%s: BIC %q is not in OCBC's BI-FAST participant list", t.CustomerRef, t.BankBIC)
	}
	inHouse := IsInHouse(t.BankBIC)
	amount, err := formatAmount(t.Amount, inHouse)
	if err != nil {
		return "", fmt.Errorf("%s: %w", t.CustomerRef, err)
	}

	// An Internal Fund Transfer has no beneficiary bank and no TLV block;
	// every other field is as for BI-FAST (OCBC's converter writes both from
	// the same columns).
	productType := "FAST"
	if inHouse {
		productType = "IFT "
	}

	var b strings.Builder
	b.Grow(LineLength)

	b.WriteString(text(cfg.OrgID, 30))
	b.WriteString(productType)
	b.WriteString(text(t.CustomerRef, 20))
	b.WriteString(valueDate.In(Jakarta).Format("20060102"))
	b.WriteString("IDR")
	b.WriteString(text(cfg.DebitAccountNo, 19))
	b.WriteString("IDR")
	b.WriteString(text(t.AccountNumber, 19))
	b.WriteString("IDR")
	b.WriteString(amount)
	b.WriteString(text(t.Remarks, RemarksLength))

	// FX block: FxType, FxDealerName, FxDealRef1, FxDealAmt1, reserved,
	// reserved amount, SwiftChargesMethod.
	b.WriteString(blank(1 + 35 + 30))
	b.WriteString("000000.0000000")
	b.WriteString(blank(35))
	b.WriteString("000000.0000000")
	b.WriteString(blank(3))

	b.WriteString(text(cfg.SenderName, 35))
	b.WriteString(blank(300)) // SenderAddr1-3
	b.WriteString(text(t.AccountName, 100))
	b.WriteString(blank(300)) // PayeeAddr1-3

	b.WriteString(blank(3)) // BeneBankID: must stay blank
	if inHouse {
		b.WriteString(blank(20 + 100)) // no beneficiary bank
	} else {
		b.WriteString(text(t.BankBIC, 20))
		// The participant name, verbatim: OCBC matches it exactly, and some
		// names contain '&' or parentheses, which the sanitizer would drop.
		b.WriteString(pad(bankName, 100))
	}
	b.WriteString(blank(50)) // BeneBankBranchName: must stay blank
	b.WriteString(blank(2))  // BeneBankCountryCode
	b.WriteString(blank(19)) // LLD / compliance

	// DoubleCheck_CustRefNo on, DoubleCheck_Amt/Ccy off, no favourite, no
	// template.
	b.WriteString("1000")

	// Sender notification: completed, rejected, suspected; channel; address.
	if cfg.NotifySenderEmail != "" {
		b.WriteString("1111")
		b.WriteString("EMAIL")
		b.WriteString(pad(cfg.NotifySenderEmail, 100)) // keeps its case and '@'
	} else {
		b.WriteString("0000")
		b.WriteString(blank(5 + 100))
	}

	// Beneficiary notification: on; channel; address.
	if t.NotifyEmail != "" {
		b.WriteString("1")
		b.WriteString("EMAIL")
		b.WriteString(pad(t.NotifyEmail, MaxEmailLength)) // keeps its case and '@'
	} else {
		b.WriteString("0")
		b.WriteString(blank(5 + MaxEmailLength))
	}

	b.WriteString("0" + blank(2) + "0 " + blank(8) + blank(8)) // not recurring
	b.WriteString(blank(1 + 40 + 100 + 20))                    // not saved as beneficiary
	b.WriteString(blank(20))                                   // UnderlyingType, UnderlyingDoc

	if b.Len() != tlvStart {
		return "", fmt.Errorf("internal error: TLV block starts at %d, want %d", b.Len()+1, tlvStart+1)
	}

	if !inHouse {
		b.WriteString(tlv("1006", "FAST01"))
		b.WriteString(tlv("1008", "IDR"))
		b.WriteString(tlv("1009", cfg.DebitAccountNo))
		b.WriteString(tlv("1010", cfg.PurposeCode))
	}

	if b.Len() > LineLength {
		return "", fmt.Errorf("%s: line is %d characters, more than %d", t.CustomerRef, b.Len(), LineLength)
	}

	return pad(b.String(), LineLength), nil
}

// File returns the upload file of the transfers. It writes nothing unless
// every transfer is valid, and refuses a customer ref used twice.
func File(cfg Config, valueDate time.Time, transfers []Transfer) ([]byte, error) {
	if !cfg.Configured() {
		return nil, ErrNotConfigured
	}
	if len(transfers) == 0 {
		return nil, errors.New("no transfers")
	}

	seen := make(map[string]bool, len(transfers))
	var b strings.Builder
	b.Grow(len(transfers) * (LineLength + 2))

	for _, t := range transfers {
		if seen[t.CustomerRef] {
			return nil, fmt.Errorf("customer ref %q is used twice", t.CustomerRef)
		}
		seen[t.CustomerRef] = true

		line, err := Line(cfg, valueDate, t)
		if err != nil {
			return nil, err
		}

		b.WriteString(line)
		b.WriteString("\r\n")
	}

	return []byte(b.String()), nil
}

// formatAmount formats a whole number of rupiah as 18 zero-padded
// characters with two decimals, e.g. 10000 → "000000000010000.00". Only
// BI-FAST amounts are capped at MaxAmount.
func formatAmount(amount decimal.Decimal, inHouse bool) (string, error) {
	if !amount.IsPositive() {
		return "", fmt.Errorf("amount %s must be positive", amount)
	}
	if !amount.Equal(amount.Truncate(0)) {
		return "", fmt.Errorf("amount %s must be a whole number of rupiah", amount)
	}
	if !inHouse && amount.GreaterThan(MaxAmount) {
		return "", fmt.Errorf("amount %s is more than the BI-FAST limit of %s", amount, MaxAmount)
	}

	if amount.GreaterThan(maxAmountField) {
		return "", fmt.Errorf("amount %s is too large", amount)
	}

	s := amount.Truncate(0).String() + ".00"
	return strings.Repeat("0", 18-len(s)) + s, nil
}

// SanitizeText returns s as it is written to a text field of the file:
// upper-cased, with only A-Z, 0-9, space and , . / - ' kept. Show it to whoever
// types a remark or a name, so they see what the beneficiary will see.
func SanitizeText(s string) string {
	return sanitize(s)
}

// sanitize upper-cases s and keeps only A-Z, 0-9, space and , . / - '.
func sanitize(s string) string {
	s = strings.ToUpper(s)
	return strings.Map(func(r rune) rune {
		switch {
		case 'A' <= r && r <= 'Z', '0' <= r && r <= '9':
			return r
		case strings.ContainsRune(" ,./-'", r):
			return r
		}
		return -1
	}, s)
}

// text returns s sanitized, truncated to width and space-padded.
func text(s string, width int) string {
	s = sanitize(s)
	if len(s) > width {
		s = s[:width]
	}

	return pad(s, width)
}

func pad(s string, width int) string {
	if len(s) >= width {
		return s
	}

	return s + blank(width-len(s))
}

func blank(n int) string {
	return strings.Repeat(" ", n)
}

func tlv(tag, value string) string {
	return tag + fmt.Sprintf("%04d", len(value)) + value
}
