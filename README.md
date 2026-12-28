# ocbc-bifast-generator

A Go package that writes **OCBC Business "Non Bulk File Upload"** files for
paying many Indonesian bank accounts from an OCBC Indonesia account in one
upload: salaries, supplier invoices, and so on. Transfers to other banks are
**BI-FAST** (`FAST01`); transfers to OCBC accounts are **Internal Fund
Transfers** (`IFT`), because OCBC does not accept BI-FAST to itself. One file
can mix both.

```go
import bifast "github.com/turfaa/ocbc-bifast-generator"

cfg := bifast.Config{
	OrgID:          "ORGID",        // OCBC Business organisation ID
	DebitAccountNo: "123456789012", // the OCBC account paying
	SenderName:     "PT Contoh",    // shown to the beneficiary, ≤ 35 chars
	PurposeCode:    "03",           // 01 Investment, 02 Transfer of Wealth, 03 Purchase, 99 Others
	// NotifySenderEmail: "finance@example.com", // optional
}

file, err := bifast.File(cfg, valueDate, []bifast.Transfer{{
	CustomerRef:   "INV2026-1", // ≤ 20 chars; OCBC refuses a ref it has seen
	BankBIC:       "CENAIDJA",  // from bifast.Participants()
	AccountNumber: "1234567890",
	AccountName:   "Nama Penerima",
	Amount:        decimal.NewFromInt(1_500_000), // whole rupiah, ≤ Rp 250.000.000
	Remarks:       "Pembayaran faktur 123",       // ≤ 100 chars after SanitizeText
	// NotifyEmail: "penerima@example.com", // optional: OCBC emails the beneficiary
}})
```

`File` writes nothing unless every transfer is valid, and refuses a customer
ref used twice.

## File layout

Every line is one transfer: a fixed-width record of exactly **7709** ASCII
characters, terminated by CRLF, with no header or trailer. The main fields
(1-based positions):

| Position | Length | Field |
| --- | --- | --- |
| 1 | 30 | Organisation ID |
| 31 | 4 | Product type, `FAST` |
| 35 | 20 | Customer reference |
| 55 | 8 | Value date, `YYYYMMDD` in Asia/Jakarta |
| 63 | 3 + 19 | Debit currency `IDR` + debit account |
| 85 | 3 + 19 | Credit currency `IDR` + beneficiary account |
| 107 | 3 + 18 | Amount currency `IDR` + amount, `000000001500000.00` |
| 128 | 100 | Remarks |
| 360 | 35 | Sender name |
| 695 | 100 | Beneficiary account name |
| 1098 | 20 | Beneficiary bank BIC |
| 1118 | 100 | Beneficiary bank name, exactly as in OCBC's participant list |
| 1289 | 4 | Duplicate checks: customer ref on, amount and currency off (`1000`) |
| 1293 | 109 | Sender e-mail notification (completed, rejected, suspected) |
| 1402 | 106 | Beneficiary e-mail notification: `1` + `EMAIL` + address, or `0` and blanks |
| 1710 | … | TLV block: `1006` product `FAST01`, `1008` `IDR`, `1009` debit account, `1010` purpose code |

An **IFT** line (beneficiary bank `NISPIDJA`, OCBC, or `SYONIDJ1`, OCBC UUS)
is the same record with product type `IFT` and with the beneficiary bank
BIC and name and the TLV block left blank. Its layout comes from the IFT
branch of OCBC's converter macro (version 14032026); `testdata/golden_ift.txt`
emulates that macro's output and pins the bytes.

Text fields are upper-cased and keep only `A–Z 0–9`, space and `, . / - '`
(`SanitizeText`); bank names are written verbatim. The rest of each line is
spaces. The layout was reverse-engineered from OCBC's NonBulk Fund Transfer
converter and verified by uploads to OCBC Business; `testdata/golden.txt`
pins the bytes. The beneficiary notification follows the converter's field
widths and the sender notification's values, but no upload with it on has been
verified yet: try a single transfer first.

## Rules enforced

- The amount is a positive whole number of rupiah. BI-FAST amounts are at
  most Rp 250.000.000 (`MaxAmount`); IFT amounts have no such limit.
- The beneficiary bank is on OCBC's BI-FAST participant list
  (`participants.json`, from OCBC Business → General Info → BI-FAST
  Participant) or is OCBC itself (`OCBCBIC`, listed as "BANK OCBC NISP" by
  `Participants`). `IsInHouse` tells which transfers are written as IFT.
- Notification e-mail addresses are valid and at most 100 characters
  (`ValidEmail`).
- Account numbers are 1–19 digits; customer refs 1–20 characters.

## Updating the participant list

OCBC rejects a line whose bank name differs from its list ("INVALID
BENEFICIARY BANK INFORMATION"). When a bank joins or is renamed, copy the list
from OCBC Business into `participants.json` and update the count in
`TestParticipants`.

## Contributing

This repository is public. Never commit real account numbers, organisation
IDs, names or e-mail addresses, in code, tests or test data.

## License

MIT
