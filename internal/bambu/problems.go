package bambu

import (
	"regexp"
	"strings"

	"github.com/agentic-software-engineers/print-station/internal/printer"
)

// ams starts the codes of every AMS. The two digits after the kind of AMS are the number of the unit, and FF is the roll outside.
const ams = `(?:07|12|18)`

// inside is the number of a unit, and not the roll outside. There the same code asks a person to do something by hand.
const inside = `[0-9A-E].`

// problems says what the codes mean, and the first one that fits counts. Codes that are not here are rare, or ask for
// something only the screen of the printer explains. A short code has 8 digits, and one of the health system (HMS) 16.
var problems = []struct {
	kind printer.ProblemKind
	code *regexp.Regexp
}{
	{printer.FilamentSwitched, codes(ams + `..2[0-3]0000030002`)},
	{printer.FilamentEmpty, codes(`0300(8004|8015)`, ams+`..(8011|801A|8030|C030)`, ams+`..2[0-3]00(0002000[125]|00030001)`, ams+`..7[0-3]0000020007`)},
	{printer.FilamentBroken, codes(ams+`..2[0-3]00000200(03|15)`, ams+inside+`2[0-3]0000020004`)},
	{printer.CutterStuck, codes(`0300800B`, ams+`..(8001|8002)`, ams+`..45000002000[123]`)},
	{printer.TagUnread, codes(ams+`..(4025|C090)`, ams+`..2[0-3]000001008[1-6]`, ams+`..2[0-3]0000020057`, ams+`..3[0-3]00(00020002|00020059|00030003)`, `05000400000200(1.)`)},
	{printer.NozzleClogged, codes(`0300(4006|800D|8016|801A|801C|801E|802F)`, `0C008040`, ams+inside+`8007`, ams+`..(8013|8016)`, `07..2[0-3]0000020009`, `12..2[0-3]0000020006`, ams+`..7[0-3]000002000[36]`, `0C0003000003(000D|0010)`)},
	{printer.FilamentStuck, codes(ams+`..(8003|8004|8005|8006|8010|C006|C008|C009)`, ams+`..1[0-3]0000(010001|020002)`, ams+`..2[0-3]00000200(1[0126789]|2[01245])`, ams+`..6[0-3]0000020001`, ams+`..7[0-3]000002000[1245]`, ams+`..010000020002`)},
	{printer.AMSUnreachable, codes(ams+`..(801B|801C)`, ams+inside+`C008`, `050[0-3]40(98|A3|C0)`, ams+`..50000002000[12]`, ams+`..400000020003`, `0500030000010003`, `05000400000100(25|49)`)},
	{printer.NozzleDirty, codes(`03008014`, `0C00(803F|8043)`, `0C000300000200(0E|1C)`)},
	{printer.NozzleMissing, codes(`0300(401F|4031|8021)`, `030018000001000B`)},
	{printer.NozzleDiffers, codes(`0500(4038|403C|803C|8053)`)},
	{printer.HeatWrong, codes(`0300(8008|8009|801B|806E|806F)`, `030001000001000[1-8A-D]`, `0300(02|1E)000001000[1-8]`)},
	{printer.PlateMissing, codes(`0300(8006|8019)`, `0500(4095|8061|8062|808C|809B)`, `0C008009`, `03000D000001000[3-9A]`, `03000D000002000[3-9A]`, `0C0003000002000C`)},
	{printer.PlateDiffers, codes(`03008011`, `05008051`)},
	{printer.BedOccupied, codes(`03008017`, `0500806E`, `0C00(8015|8017)`, `0C00030000020010`, `03002C0000010001`)},
	{printer.Blocked, codes(`0300(4000|4002|4009|4023|4032|4038|4057|800C|8059)`, `03000D00000100(0B|0C)`, `03000D0000020001`, `03001800000100(05|06)`, `030020000001000[12]`, `03002D0000010006`, `0300E50000020001`)},
	{printer.PrintLooksWrong, codes(`0300(8002|8003)`, `05008099`, `0C00(8001|8042|C003|C004)`, `0C000300000300(07|08|1B)`)},
	{printer.WastePiledUp, codes(`0300800A`, `0C00(8005|C006)`, `0C00030000030006`)},
	{printer.CoverOff, codes(`03008005`, `05008040`, `0300120000020001`)},
	{printer.DoorOpen, codes(`0300(404B|800F|8042)`, `0300960000(010001|030001)`, `03009[789]0000010001`, `0500040000030008`)},
	{printer.FanSlow, codes(`0300(4005|8010)`, `0300(03|04|17|31|32|33|35|36|39|3A|3C|3D|3E)00........`)},
	{printer.PowerLost, codes(`03008007`)},
	{printer.PausedByHand, codes(`0300(8001|8013)`)},
	{printer.Canceled, codes(`0300400C`, `0500400E`)},
	{printer.FileUnreadable, codes(`0500(4003|4046)`, `0502(402D|402E|402F|4030)`, `0500040000010003`)},
	{printer.FileDiffers, codes(`0500(4037|8036)`)},
	{printer.CardMissing, codes(`0300800E`, `0500(400C|8013)`, `0500010000030007`)},
	{printer.CardFull, codes(`0500(4006|4015)`, `0500010000030004`, `0500030000020020`)},
	{printer.CardBroken, codes(`0500(4016|402E|402F|C010)`, `050001000003000[56]`, `050003000002000D`, `0500030000030022`)},
	{printer.NoInternet, codes(`05004001`, `050002000002000[123457]`)},
	{printer.NeedsRestart, codes(`05000300000100(0[124568]|23)`)},
}

func codes(patterns ...string) *regexp.Regexp {
	return regexp.MustCompile(`^(?:` + strings.Join(patterns, "|") + `)$`)
}

// problem reads a code the way the report of the printer writes it.
func problem(code string) printer.Problem {
	digits := strings.ReplaceAll(strings.TrimPrefix(code, healthPrefix), "-", "")
	p := printer.Problem{Code: code, Kind: printer.OtherProblem, Help: "https://wiki.bambulab.com/en/hms/error-code"}
	// Bambu Studio opens the same address for a message of the health system. It also sends the serial number, which stays here.
	if strings.HasPrefix(code, healthPrefix) {
		p.Help = "https://e.bambulab.com/index.php?e=" + digits + "&s=device_hms&lang={language}"
	}
	for _, known := range problems {
		if known.code.MatchString(digits) {
			p.Kind = known.kind
			break
		}
	}
	return p
}
