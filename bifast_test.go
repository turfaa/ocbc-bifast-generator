package bifast

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// goldenConfig, goldenDate and goldenTransfers are the synthetic input of
// testdata/golden.txt: a BSI line and a BJB line, whose bank name has an '&'.
// Every value is made up.
var (
	goldenConfig = Config{
		OrgID:             "ORGID",
		DebitAccountNo:    "123456789012",
		SenderName:        "Penggajian Apotek Contoh",
		PurposeCode:       "03",
		NotifySenderEmail: "payroll@example.com",
	}
	goldenDate      = time.Date(2026, 12, 1, 9, 0, 0, 0, Jakarta)
	goldenTransfers = []Transfer{
		{CustomerRef: "GJ202611-1", AccountNumber: "1111111111", AccountName: "Nama Karyawan A", Amount: decimal.NewFromInt(1_500_000), Remarks: "GAJI NOVEMBER 2026", BankBIC: "BSMDIDJA"},
		{CustomerRef: "GJ202611-2", AccountNumber: "2222222222", AccountName: "Nama Karyawan B", Amount: decimal.NewFromInt(2_750_000), Remarks: "GAJI NOVEMBER 2026", BankBIC: "PDJBIDJA"},
	}
)

// The SHA-256 of the reference generator's output for the golden input, which
// writes DoubleCheck_CustRefNo as 0.
const referenceSHA256 = "e3c0b81abe4eb45e1e048b28256445012c6242020e10478552c8fff0b9c66f68"

func TestFileMatchesGolden(t *testing.T) {
	got, err := File(goldenConfig, goldenDate, goldenTransfers)
	if err != nil {
		t.Fatalf("File: %v", err)
	}

	want, err := os.ReadFile("testdata/golden.txt")
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, want) {
		gotLines, wantLines := strings.Split(string(got), "\r\n"), strings.Split(string(want), "\r\n")
		for i := range min(len(gotLines), len(wantLines)) {
			if gotLines[i] != wantLines[i] {
				for j := range min(len(gotLines[i]), len(wantLines[i])) {
					if gotLines[i][j] != wantLines[i][j] {
						t.Fatalf("line %d differs from position %d: got %q, want %q", i+1, j+1, around(gotLines[i], j), around(wantLines[i], j))
					}
				}
				t.Fatalf("line %d: got %d characters, want %d", i+1, len(gotLines[i]), len(wantLines[i]))
			}
		}
		t.Fatalf("got %d lines, want %d", len(gotLines), len(wantLines))
	}
}

func around(s string, i int) string {
	return s[max(0, i-10):min(len(s), i+30)]
}

// The golden file is the verified reference output with only position 1289
// changed.
func TestGoldenIsReferenceWithDoubleCheck(t *testing.T) {
	golden, err := os.ReadFile("testdata/golden.txt")
	if err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(string(golden), "\r\n")
	if len(lines) != 3 || lines[2] != "" {
		t.Fatalf("want 2 CRLF-terminated lines, got %d parts", len(lines))
	}

	var reference strings.Builder
	for _, line := range lines[:2] {
		if len(line) != LineLength {
			t.Fatalf("line is %d characters, want %d", len(line), LineLength)
		}
		if line[1288:1292] != "1000" {
			t.Fatalf("positions 1289-1292 = %q, want 1000", line[1288:1292])
		}
		reference.WriteString(line[:1288] + "0" + line[1289:] + "\r\n")
	}

	sum := sha256.Sum256([]byte(reference.String()))
	if got := hex.EncodeToString(sum[:]); got != referenceSHA256 {
		t.Fatalf("reference SHA-256 = %s, want %s", got, referenceSHA256)
	}
}

func TestLineFields(t *testing.T) {
	cfg := goldenConfig
	cfg.NotifySenderEmail = ""

	line, err := Line(cfg, time.Date(2026, 11, 30, 23, 30, 0, 0, time.UTC), Transfer{
		CustomerRef:   "GJ202610-7",
		BankBIC:       "BKCHIDJA",
		AccountNumber: "0123456789",
		AccountName:   "Siti Nur'aini, S.Farm. (Apt) – ÄB",
		Amount:        decimal.NewFromInt(10_000),
		Remarks:       "Gaji Oktober 2026",
	})
	if err != nil {
		t.Fatalf("Line: %v", err)
	}

	field := func(pos, length int) string { return line[pos-1 : pos-1+length] }
	trimmed := func(pos, length int) string { return strings.TrimRight(field(pos, length), " ") }

	checks := []struct {
		name      string
		got, want string
	}{
		{"ProductType", field(31, 4), "FAST"},
		{"CustomerRef", trimmed(35, 20), "GJ202610-7"},
		// 23:30 UTC on the 30th is the 1st in Jakarta.
		{"ValueDate", field(55, 8), "20261201"},
		{"CreditAcct", trimmed(85, 22), "IDR0123456789"},
		{"TransferAmount", field(110, 18), "000000000010000.00"},
		{"Remarks", trimmed(128, 100), "GAJI OKTOBER 2026"},
		{"PayeeName", trimmed(695, 100), "SITI NUR'AINI, S.FARM. APT  B"},
		{"BeneBankID", field(1095, 3), "   "},
		{"BIC", trimmed(1098, 20), "BKCHIDJA"},
		{"BeneBankName", trimmed(1118, 100), "BANK OF CHINA (HONG KONG) LIMITED CABANG JAKARTA"},
		{"BranchName", field(1218, 50), strings.Repeat(" ", 50)},
		{"DoubleCheck", field(1289, 4), "1000"},
		{"SenderNotification", field(1293, 109), strings.Repeat("0", 4) + strings.Repeat(" ", 105)},
		{"TLV", trimmed(1710, 6000), "10060006FAST0110080003IDR10090012123456789012" + "1010000203"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.name, c.got, c.want)
		}
	}

	if len(line) != LineLength {
		t.Errorf("line is %d characters, want %d", len(line), LineLength)
	}
	if !regexp.MustCompile(`^[\x20-\x7e]*$`).MatchString(line) {
		t.Error("line has non-printable or non-ASCII characters")
	}
}

// The TLV length of the debit account follows the account, unlike the macro,
// which always writes 0012.
func TestTLVLengthFollowsDebitAccount(t *testing.T) {
	cfg := goldenConfig
	cfg.DebitAccountNo = "98765"

	line, err := Line(cfg, goldenDate, goldenTransfers[0])
	if err != nil {
		t.Fatal(err)
	}
	if got := line[1709 : 1709+60]; !strings.HasPrefix(got, "10060006FAST0110080003IDR1009000598765"+"1010000203") {
		t.Errorf("TLV = %q", got)
	}
}

func TestLineRejects(t *testing.T) {
	valid := goldenTransfers[0]

	cases := map[string]func(*Transfer){
		"zero amount":       func(t *Transfer) { t.Amount = decimal.Zero },
		"negative amount":   func(t *Transfer) { t.Amount = decimal.NewFromInt(-1) },
		"fractional amount": func(t *Transfer) { t.Amount = decimal.RequireFromString("100.5") },
		"huge amount":       func(t *Transfer) { t.Amount = decimal.RequireFromString("1000000000000000") },
		"unknown BIC":       func(t *Transfer) { t.BankBIC = "XXXXIDJA" },
		"account letters":   func(t *Transfer) { t.AccountNumber = "12A4" },
		"account too long":  func(t *Transfer) { t.AccountNumber = strings.Repeat("1", 20) },
		"empty name":        func(t *Transfer) { t.AccountName = "@@@" },
		"long ref":          func(t *Transfer) { t.CustomerRef = strings.Repeat("A", 21) },
		"lower-case ref":    func(t *Transfer) { t.CustomerRef = "gj1" },
		"bad notify email":  func(t *Transfer) { t.NotifyEmail = "not an email" },
		"long notify email": func(t *Transfer) { t.NotifyEmail = strings.Repeat("a", 100) + "@example.com" },
		"over BI-FAST cap":  func(t *Transfer) { t.Amount = MaxAmount.Add(decimal.NewFromInt(1)) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			tr := valid
			mutate(&tr)
			if _, err := Line(goldenConfig, goldenDate, tr); err == nil {
				t.Error("want an error")
			}
		})
	}

	// The BI-FAST cap itself is allowed.
	tr := valid
	tr.Amount = MaxAmount
	line, err := Line(goldenConfig, goldenDate, tr)
	if err != nil {
		t.Fatal(err)
	}
	if got := line[109:127]; got != "000000250000000.00" {
		t.Errorf("amount = %q", got)
	}
}

func TestFileRejects(t *testing.T) {
	if _, err := File(Config{}, goldenDate, goldenTransfers); err != ErrNotConfigured {
		t.Errorf("unconfigured: err = %v, want ErrNotConfigured", err)
	}
	if _, err := File(goldenConfig, goldenDate, nil); err == nil {
		t.Error("no transfers: want an error")
	}

	dup := []Transfer{goldenTransfers[0], goldenTransfers[0]}
	if _, err := File(goldenConfig, goldenDate, dup); err == nil {
		t.Error("duplicate customer ref: want an error")
	}

	// One bad transfer means no file at all.
	bad := []Transfer{goldenTransfers[0], goldenTransfers[1]}
	bad[1].BankBIC = "NOPE"
	if out, err := File(goldenConfig, goldenDate, bad); err == nil || out != nil {
		t.Errorf("bad transfer: got %d bytes, err %v", len(out), err)
	}
}

func TestConfigValidate(t *testing.T) {
	if err := goldenConfig.Validate(); err != nil {
		t.Fatalf("golden config: %v", err)
	}

	cases := map[string]func(*Config){
		"debit letters":  func(c *Config) { c.DebitAccountNo = "12-34" },
		"purpose":        func(c *Config) { c.PurposeCode = "04" },
		"email":          func(c *Config) { c.NotifySenderEmail = "not an email" },
		"long sender":    func(c *Config) { c.SenderName = strings.Repeat("A", 36) },
		"org id symbols": func(c *Config) { c.OrgID = "@@" },
	}
	for name, mutate := range cases {
		cfg := goldenConfig
		mutate(&cfg)
		if err := cfg.Validate(); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}

	if (Config{PurposeCode: "03"}).Configured() {
		t.Error("a config with only the default purpose code is not configured")
	}
}

func TestSanitizeText(t *testing.T) {
	if got := SanitizeText("Faktur #12/a, PT. Maju & Jaya (O'Neil)"); got != "FAKTUR 12/A, PT. MAJU  JAYA O'NEIL" {
		t.Errorf("SanitizeText = %q", got)
	}
}

func TestLongRemarksAreCut(t *testing.T) {
	tr := goldenTransfers[0]
	tr.Remarks = strings.Repeat("AB", 60)

	line, err := Line(goldenConfig, goldenDate, tr)
	if err != nil {
		t.Fatal(err)
	}
	if got := line[127 : 127+RemarksLength]; got != strings.Repeat("AB", 50) {
		t.Errorf("remarks = %q", got)
	}
}

func TestParticipants(t *testing.T) {
	list := Participants()
	// OCBC's 122 BI-FAST participants, plus OCBC itself.
	if len(list) != 123 {
		t.Errorf("got %d participants, want 123", len(list))
	}
	if name, ok := BankName(OCBCBIC); !ok || name != "BANK OCBC NISP" {
		t.Errorf("OCBCBIC = %q, %v", name, ok)
	}

	bic := regexp.MustCompile(`^[A-Z0-9]{8}([A-Z0-9]{3})?$`)
	for _, p := range list {
		if !bic.MatchString(p.BIC) {
			t.Errorf("bad BIC %q", p.BIC)
		}
		if p.Name == "" || len(p.Name) > 100 || !regexp.MustCompile(`^[\x20-\x7e]+$`).MatchString(p.Name) {
			t.Errorf("%s: bad name %q", p.BIC, p.Name)
		}
	}

	// The names that differ from OCBC's own manual-transfer screens.
	if name, _ := BankName("BSMDIDJA"); name != "BANK SYARIAH INDONESIA" {
		t.Errorf("BSMDIDJA = %q", name)
	}
	if name, _ := BankName("PDJBIDJA"); name != "BANK PEMBANGUNAN DAERAH JAWA BARAT & BANTEN" {
		t.Errorf("PDJBIDJA = %q", name)
	}
}

// iftConfig, iftDate and iftTransfers are the synthetic input of
// testdata/golden_ift.txt, which emulates OCBC's converter macro
// (RunNonBulk) for two IFT rows: one over the BI-FAST cap to an OCBC account,
// one to an OCBC UUS account. Every value is made up.
var (
	iftConfig    = goldenConfig
	iftDate      = time.Date(2026, 12, 12, 13, 0, 0, 0, Jakarta)
	iftTransfers = []Transfer{
		{CustomerRef: "HT2612-1-1", BankBIC: OCBCBIC, AccountNumber: "3333333333", AccountName: "PT Supplier Contoh", Amount: decimal.NewFromInt(300_000_000), Remarks: "Pembayaran faktur 123"},
		{CustomerRef: "HT2612-1-2", BankBIC: OCBCSyariahBIC, AccountNumber: "4444444444", AccountName: "Nama Karyawan C", Amount: decimal.NewFromInt(1_500_000), Remarks: "GAJI NOVEMBER 2026"},
	}
)

func TestIFTFileMatchesGolden(t *testing.T) {
	got, err := File(iftConfig, iftDate, iftTransfers)
	if err != nil {
		t.Fatalf("File: %v", err)
	}

	want, err := os.ReadFile("testdata/golden_ift.txt")
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, want) {
		gotLines, wantLines := strings.Split(string(got), "\r\n"), strings.Split(string(want), "\r\n")
		for i := range min(len(gotLines), len(wantLines)) {
			for j := range min(len(gotLines[i]), len(wantLines[i])) {
				if gotLines[i][j] != wantLines[i][j] {
					t.Fatalf("line %d differs from position %d: got %q, want %q", i+1, j+1, around(gotLines[i], j), around(wantLines[i], j))
				}
			}
		}
		t.Fatal("files differ")
	}
}

func TestInHouse(t *testing.T) {
	for bic, want := range map[string]bool{OCBCBIC: true, OCBCSyariahBIC: true, "CENAIDJA": false, "": false} {
		if got := IsInHouse(bic); got != want {
			t.Errorf("IsInHouse(%q) = %v, want %v", bic, got, want)
		}
	}
}

// A file can mix BI-FAST and IFT lines.
func TestMixedFile(t *testing.T) {
	out, err := File(goldenConfig, goldenDate, []Transfer{goldenTransfers[0], iftTransfers[1]})
	if err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(string(out), "\r\n")
	if got := lines[0][30:34]; got != "FAST" {
		t.Errorf("line 1 product = %q", got)
	}
	if got := lines[1][30:34]; got != "IFT " {
		t.Errorf("line 2 product = %q", got)
	}
	if got := strings.TrimRight(lines[1][1094:1094+3+20+100+50], " "); got != "" {
		t.Errorf("IFT bank fields = %q, want blank", got)
	}
	if got := strings.TrimRight(lines[1][tlvStart:], " "); got != "" {
		t.Errorf("IFT TLV = %q, want none", got)
	}
}

// NotifyEmail fills only the beneficiary notification (positions 1402-1507),
// for BI-FAST and IFT lines, and leaves the sender's as configured.
func TestBeneficiaryNotification(t *testing.T) {
	const email = "Penerima.Contoh+gaji@example.com"

	for _, senderEmail := range []string{"", "payroll@example.com"} {
		for _, tr := range []Transfer{goldenTransfers[0], iftTransfers[1]} {
			cfg := goldenConfig
			cfg.NotifySenderEmail = senderEmail

			off, err := Line(cfg, goldenDate, tr)
			if err != nil {
				t.Fatal(err)
			}
			tr.NotifyEmail = email
			on, err := Line(cfg, goldenDate, tr)
			if err != nil {
				t.Fatal(err)
			}

			if len(on) != LineLength {
				t.Errorf("line is %d characters, want %d", len(on), LineLength)
			}
			if got, want := off[1401:1507], "0"+strings.Repeat(" ", 105); got != want {
				t.Errorf("off = %q", got)
			}
			if got, want := on[1401:1507], "1EMAIL"+email+strings.Repeat(" ", 100-len(email)); got != want {
				t.Errorf("on = %q, want %q", got, want)
			}
			if on[:1401] != off[:1401] || on[1507:] != off[1507:] {
				t.Error("NotifyEmail changed other fields")
			}
			if senderEmail == "" && strings.Contains(on[:1401], "@") {
				t.Error("the sender notification has an address")
			}
		}
	}
}
