package textwidth

import "testing"

func TestRune_ControlAndCombining_AreZeroColumns(t *testing.T) {
	for _, c := range []rune{0, '\t', '\x1b', 0x7f, 0x9b, '\u0301', '\u200d', 'ᅡ'} {
		if got := Rune(c); got != 0 {
			t.Errorf("Rune(%U) = %d, want 0", c, got)
		}
	}
}

func TestRune_EastAsianAndEmoji_AreTwoColumns(t *testing.T) {
	for _, c := range "あア日本한Ａ😀🚀🫠⌚⏩⏰⏳◽☔♈♿⚓⚡⚪⚽⛄⛔⛪⛵⛽✅✊✨❌❓❗➕➰➿⬛⭐⭕🀄🃏🆎🆗🈁🈯🉐𛀀𗀀" {
		if got := Rune(c); got != 2 {
			t.Errorf("Rune(%q %U) = %d, want 2", c, c, got)
		}
	}
}

func TestRune_NarrowSymbols_AreOneColumn(t *testing.T) {
	for _, c := range "a ✓✗❯→×é·⚠✔↵" {
		if got := Rune(c); got != 1 {
			t.Errorf("Rune(%q %U) = %d, want 1", c, c, got)
		}
	}
}

func TestString_MixedText_SumsEveryRune(t *testing.T) {
	cases := map[string]int{"": 0, "hello": 5, "ab日本cd": 8, "e\u0301": 1}
	for s, want := range cases {
		if got := String(s); got != want {
			t.Errorf("String(%q) = %d, want %d", s, got, want)
		}
	}
}

func TestWide_Ranges_AreSortedAndDisjoint(t *testing.T) {
	for i, r := range wide {
		if r.first > r.last || i > 0 && r.first <= wide[i-1].last {
			t.Errorf("range %d (%U-%U) is out of order", i, r.first, r.last)
		}
	}
}
