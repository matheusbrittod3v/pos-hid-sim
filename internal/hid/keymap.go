package hid

// KeyReport representa um relatório HID Boot Keyboard padrão de 8 bytes:
// [modifier, reserved(0x00), key0, key1, key2, key3, key4, key5].
type KeyReport = [8]byte

const (
	ModLeftShift uint8 = 0x02
	KeyEnter     uint8 = 0x28
)

type keyMapping struct {
	usage    uint8
	modifier uint8
}

// asciiToHID mapeia caracteres ASCII imprimíveis para layout US USB HID.
var asciiToHID = func() map[rune]keyMapping {
	m := make(map[rune]keyMapping, 96)

	// a-z e A-Z (usage 0x04..0x1D)
	for i := uint8(0); i < 26; i++ {
		m[rune('a'+i)] = keyMapping{usage: 0x04 + i}
		m[rune('A'+i)] = keyMapping{usage: 0x04 + i, modifier: ModLeftShift}
	}

	// 1-9 (usage 0x1E..0x26) e 0 (usage 0x27)
	for i := uint8(0); i < 9; i++ {
		m[rune('1'+i)] = keyMapping{usage: 0x1E + i}
	}
	m['0'] = keyMapping{usage: 0x27}

	// Símbolos sem Shift
	plain := map[rune]uint8{
		' ':  0x2C,
		'-':  0x2D,
		'=':  0x2E,
		'[':  0x2F,
		']':  0x30,
		'\\': 0x31,
		';':  0x33,
		'\'': 0x34,
		'`':  0x35,
		',':  0x36,
		'.':  0x37,
		'/':  0x38,
		'\t': 0x2B,
	}
	for r, u := range plain {
		m[r] = keyMapping{usage: u}
	}

	// Símbolos com Shift (layout US)
	shifted := map[rune]uint8{
		'!': 0x1E,
		'@': 0x1F,
		'#': 0x20,
		'$': 0x21,
		'%': 0x22,
		'^': 0x23,
		'&': 0x24,
		'*': 0x25,
		'(': 0x26,
		')': 0x27,
		'_': 0x2D,
		'+': 0x2E,
		'{': 0x2F,
		'}': 0x30,
		'|': 0x31,
		':': 0x33,
		'"': 0x34,
		'~': 0x35,
		'<': 0x36,
		'>': 0x37,
		'?': 0x38,
	}
	for r, u := range shifted {
		m[r] = keyMapping{usage: u, modifier: ModLeftShift}
	}

	return m
}()

// EncodeKeyboardReports converte um código de barras em pares [keyDown, keyUp]
// de 8 bytes no formato USB HID Boot Keyboard.
func EncodeKeyboardReports(code string, pressEnter bool) []KeyReport {
	capHint := (len(code) + 1) * 2
	reports := make([]KeyReport, 0, capHint)
	var release KeyReport

	for _, r := range code {
		km, ok := asciiToHID[r]
		if !ok {
			continue
		}
		reports = append(reports, KeyReport{km.modifier, 0x00, km.usage}, release)
	}

	if pressEnter {
		reports = append(reports, KeyReport{0x00, 0x00, KeyEnter}, release)
	}
	return reports
}
