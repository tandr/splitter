// Copyright (c) 2026 SecuSolutions Ltd.

package splitter

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestUnicode_FieldValues verifies that multi-byte UTF-8 content in field values
// is preserved correctly when splitting on ASCII separators.
func TestUnicode_FieldValues(t *testing.T) {
	s, err := NewSplitter(',')
	require.NoError(t, err)

	testCases := []struct {
		name   string
		input  string
		expect []string
	}{
		{
			"latin extended",
			"André,São Paulo,naïve",
			[]string{"André", "São Paulo", "naïve"},
		},
		{
			"CJK characters",
			"日本語,中文,한국어",
			[]string{"日本語", "中文", "한국어"},
		},
		{
			"multibyte char immediately before separator",
			// é (0xC3 0xA9) is the last byte-pair before ','
			"café,résumé",
			[]string{"café", "résumé"},
		},
		{
			"multibyte char immediately after separator",
			"plain,日本語",
			[]string{"plain", "日本語"},
		},
		{
			"cyrillic",
			"Привет,мир",
			[]string{"Привет", "мир"},
		},
		{
			"arabic",
			"مرحبا,عالم,foo",
			[]string{"مرحبا", "عالم", "foo"},
		},
		{
			"mixed ascii and multibyte",
			"hello,wörld,café,plain",
			[]string{"hello", "wörld", "café", "plain"},
		},
		{
			"emoji (4-byte UTF-8)",
			"a,😀,b",
			[]string{"a", "😀", "b"},
		},
		{
			"empty fields with unicode neighbours",
			"café,,résumé",
			[]string{"café", "", "résumé"},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := s.Split(tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.expect, result)
		})
	}
}

// TestUnicode_ASCIIQuotesWithUnicodeContent verifies that ASCII quote enclosures
// correctly guard multi-byte UTF-8 content, including embedded separators.
func TestUnicode_ASCIIQuotesWithUnicodeContent(t *testing.T) {
	s, err := NewSplitter(',', DoubleQuotes)
	require.NoError(t, err)

	testCases := []struct {
		name   string
		input  string
		expect []string
	}{
		{
			"unicode in quoted field",
			`"André","São Paulo"`,
			[]string{`"André"`, `"São Paulo"`},
		},
		{
			"quoted field with comma and unicode — comma must not split",
			`"café, grande",plain`,
			[]string{`"café, grande"`, `plain`},
		},
		{
			"unicode before and after quoted field",
			`café,"quoted,field",résumé`,
			[]string{`café`, `"quoted,field"`, `résumé`},
		},
		{
			"CJK with comma inside quotes",
			`"日本語,中文",english`,
			[]string{`"日本語,中文"`, `english`},
		},
		{
			"multibyte immediately before opening quote",
			`café,"quoted",next`,
			[]string{`café`, `"quoted"`, `next`},
		},
		{
			"multibyte immediately after closing quote",
			`"quoted"café,next`,
			[]string{`"quoted"café`, `next`},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := s.Split(tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.expect, result)
		})
	}
}

// TestUnicode_BackslashEscape_AdjacentToMultibyte tests the escape backward-scan
// when multi-byte UTF-8 sequences appear immediately before the closing quote.
//
// This is the critical safety test for any []byte refactor: continuation bytes
// (0x80–0xBF) must not be misidentified as the backslash escape byte (0x5C).
func TestUnicode_BackslashEscape_AdjacentToMultibyte(t *testing.T) {
	s, err := NewSplitter(',', DoubleQuotesBackSlashEscaped)
	require.NoError(t, err)

	testCases := []struct {
		name        string
		input       string
		expect      []string
		expectError bool
	}{
		{
			// é = 0xC3 0xA9 — byte immediately before closing " is 0xA9, not 0x5C
			// Must NOT be treated as escaped; quote must close normally.
			name:   "multibyte char immediately before closing quote is not an escape",
			input:  `"café",plain`,
			expect: []string{`"café"`, `plain`},
		},
		{
			// Sequence inside field: \ (0x5C) then é (0xC3 0xA9) then "
			// Backward scan from ": byte before " is 0xA9 (continuation of é), not 0x5C.
			// The backslash does NOT escape the closing quote because é is between them.
			name:   "backslash before multibyte before closing quote — backslash does not escape quote",
			input:  "\"test\\é\",next",
			expect: []string{"\"test\\é\"", "next"},
		},
		{
			// The " after \ IS escaped. é comes after the escaped quote, then another "
			// closes. Verifies that a real escape still works inside unicode content.
			name:   "actual backslash escape inside unicode content",
			input:  "\"André\\\"s name\",next",
			expect: []string{"\"André\\\"s name\"", "next"},
		},
		{
			// CJK characters (3-byte UTF-8) before closing quote.
			// No byte in 語 (0xE8 0xAA 0x9E) equals 0x5C.
			name:   "3-byte CJK char immediately before closing quote",
			input:  `"日本語",next`,
			expect: []string{`"日本語"`, `next`},
		},
		{
			// 4-byte emoji before closing quote.
			// No byte in 😀 (0xF0 0x9F 0x98 0x80) equals 0x5C.
			name:   "4-byte emoji immediately before closing quote",
			input:  `"hello 😀",next`,
			expect: []string{`"hello 😀"`, `next`},
		},
		{
			// Cyrillic immediately before closing quote.
			name:   "cyrillic immediately before closing quote",
			input:  `"Привет",next`,
			expect: []string{`"Привет"`, `next`},
		},
		{
			// Real unclosed-quote error: backslash directly before closing ".
			// The \ escapes the " so the quote never closes → error.
			name:        "backslash directly before closing quote — genuinely escaped — unclosed error",
			input:       `"test\",next`,
			expectError: true,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := s.Split(tc.input)
			if tc.expectError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.expect, result)
			}
		})
	}
}

// TestUnicode_UnescapeQuotes_WithUnicode tests the UnescapeQuotes option
// with Unicode field content, verifying both quote stripping and escape handling.
func TestUnicode_UnescapeQuotes_WithUnicode(t *testing.T) {
	s, err := NewSplitter(',', DoubleQuotesBackSlashEscaped)
	require.NoError(t, err)
	s.AddDefaultOptions(UnescapeQuotes, TrimSpaces)

	testCases := []struct {
		name   string
		input  string
		expect []string
	}{
		{
			"strip quotes from unicode fields",
			`"André","São Paulo"`,
			[]string{`André`, `São Paulo`},
		},
		{
			"escaped quote inside unicode field",
			`"André\"s",plain`,
			[]string{`André"s`, `plain`},
		},
		{
			"CJK unescaped",
			`"日本語,split","中文"`,
			// comma inside quotes: one field
			[]string{`日本語,split`, `中文`},
		},
		{
			"trim spaces around unicode",
			` "café" , "résumé" `,
			[]string{`café`, `résumé`},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := s.Split(tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.expect, result)
		})
	}
}

// TestUnicode_MultibyteEnclosures tests the library's built-in multi-byte Unicode
// enclosure characters (e.g. «», ‹›, 〈〉) as enclosure delimiters.
func TestUnicode_MultibyteEnclosures(t *testing.T) {
	t.Run("DoublePointingAngleQuotes «» (U+00AB U+00BB, 2-byte UTF-8)", func(t *testing.T) {
		s, err := NewSplitter(',', DoublePointingAngleQuotes)
		require.NoError(t, err)

		testCases := []struct {
			name   string
			input  string
			expect []string
		}{
			{
				"comma inside angle quotes must not split",
				`«don't,split,this»,normal`,
				[]string{`«don't,split,this»`, `normal`},
			},
			{
				"unicode content inside angle quote enclosure",
				`«café,résumé»,plain`,
				[]string{`«café,résumé»`, `plain`},
			},
			{
				"multiple angle-quoted fields",
				`«field,one»,«field,two»`,
				[]string{`«field,one»`, `«field,two»`},
			},
			{
				"CJK with comma inside angle quotes",
				`«日本語,中文»,english`,
				[]string{`«日本語,中文»`, `english`},
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				result, err := s.Split(tc.input)
				require.NoError(t, err)
				require.Equal(t, tc.expect, result)
			})
		}
	})

	t.Run("SinglePointingAngleQuotes ‹› (U+2039 U+203A, 3-byte UTF-8)", func(t *testing.T) {
		s, err := NewSplitter(',', SinglePointingAngleQuotes)
		require.NoError(t, err)

		pts, err := s.Split(`‹field,one›,‹field,two›`)
		require.NoError(t, err)
		require.Equal(t, 2, len(pts))
		require.Equal(t, `‹field,one›`, pts[0])
		require.Equal(t, `‹field,two›`, pts[1])
	})

	t.Run("AngleBrackets 〈〉 (U+3008 U+3009, 3-byte UTF-8) as bracket enclosure", func(t *testing.T) {
		s, err := NewSplitter(',', AngleBrackets)
		require.NoError(t, err)

		pts, err := s.Split(`〈don't,split〉,normal`)
		require.NoError(t, err)
		require.Equal(t, 2, len(pts))
		require.Equal(t, `〈don't,split〉`, pts[0])
		require.Equal(t, `normal`, pts[1])
	})

	t.Run("unclosed multibyte enclosure returns error", func(t *testing.T) {
		s, err := NewSplitter(',', DoublePointingAngleQuotes)
		require.NoError(t, err)

		_, err = s.Split(`«unclosed,field`)
		require.Error(t, err)
	})
}

// TestUnicode_SubPartStrings verifies that SubPart.String() and SubPart.UnEscaped()
// return correct UTF-8 strings when field content contains multi-byte characters.
func TestUnicode_SubPartStrings(t *testing.T) {
	s, err := NewSplitter(',', DoubleQuotesBackSlashEscaped)
	require.NoError(t, err)

	capture := &unicodeSubPartCapture{}
	parts, err := s.Split(`"café","日本語","plain"`, capture)
	require.NoError(t, err)
	require.Equal(t, 3, len(parts))

	// Each part should be the full quoted string including delimiters
	require.Equal(t, `"café"`, parts[0])
	require.Equal(t, `"日本語"`, parts[1])
	require.Equal(t, `"plain"`, parts[2])

	// SubPart.String() must return the raw quoted span
	require.Equal(t, 3, len(capture.strings))
	require.Equal(t, `"café"`, capture.strings[0])
	require.Equal(t, `"日本語"`, capture.strings[1])
	require.Equal(t, `"plain"`, capture.strings[2])

	// SubPart.UnEscaped() must strip the enclosing quotes
	require.Equal(t, 3, len(capture.unescaped))
	require.Equal(t, `café`, capture.unescaped[0])
	require.Equal(t, `日本語`, capture.unescaped[1])
	require.Equal(t, `plain`, capture.unescaped[2])
}

type unicodeSubPartCapture struct {
	strings   []string
	unescaped []string
}

func (c *unicodeSubPartCapture) Apply(s string, pos int, totalLen int, captured int, skipped int, isLast bool, subParts ...SubPart) (string, bool, error) {
	for _, sp := range subParts {
		if sp.IsQuote() {
			c.strings = append(c.strings, sp.String())
			c.unescaped = append(c.unescaped, sp.UnEscaped())
		}
	}
	return s, true, nil
}

// TestUnicode_TrimSpaces verifies TrimSpaces works correctly with Unicode field content.
func TestUnicode_TrimSpaces(t *testing.T) {
	s, err := NewSplitter(',')
	require.NoError(t, err)

	pts, err := s.Split(` André , São Paulo , naïve `, TrimSpaces)
	require.NoError(t, err)
	require.Equal(t, 3, len(pts))
	require.Equal(t, `André`, pts[0])
	require.Equal(t, `São Paulo`, pts[1])
	require.Equal(t, `naïve`, pts[2])
}

// TestUnicode_AllSeparators exercises tab, pipe and semicolon separators
// (the common CSV variants used in the real pipeline) with Unicode content.
func TestUnicode_AllSeparators(t *testing.T) {
	seps := []struct {
		name string
		sep  rune
	}{
		{"tab", '\t'},
		{"pipe", '|'},
		{"semicolon", ';'},
	}
	fields := []string{"André", "São Paulo", "日本語", "plain"}

	for _, sep := range seps {
		t.Run(sep.name, func(t *testing.T) {
			s, err := NewSplitter(sep.sep, DoubleQuotesBackSlashEscaped, SingleQuotesBackSlashEscaped)
			require.NoError(t, err)

			// Build input by joining fields with the separator
			input := ""
			for i, f := range fields {
				if i > 0 {
					input += string(sep.sep)
				}
				input += f
			}
			result, err := s.Split(input)
			require.NoError(t, err)
			require.Equal(t, fields, result)
		})
	}
}

// TestUnicode_StripQuotes_WithUnicode tests StripQuotes option with Unicode content.
func TestUnicode_StripQuotes_WithUnicode(t *testing.T) {
	s, err := NewSplitter(',', DoubleQuotes)
	require.NoError(t, err)

	testCases := []struct {
		name   string
		input  string
		expect []string
	}{
		{
			"strip quotes from unicode field",
			`"André","São Paulo"`,
			[]string{`André`, `São Paulo`},
		},
		{
			"strip quotes — CJK content",
			`"日本語","中文"`,
			[]string{`日本語`, `中文`},
		},
		{
			"strip quotes — comma inside keeps field intact",
			`"café, grande",plain`,
			[]string{`café, grande`, `plain`},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := s.Split(tc.input, StripQuotes)
			require.NoError(t, err)
			require.Equal(t, tc.expect, result)
		})
	}
}

// TestUnicode_DoubleEscapedQuotes_WithUnicode tests double-escaped (CSV-style "") quotes
// with Unicode field content — both the raw split and the unescaped output.
func TestUnicode_DoubleEscapedQuotes_WithUnicode(t *testing.T) {
	t.Run("raw split", func(t *testing.T) {
		s, err := NewSplitter(',', DoubleQuotesDoubleEscaped)
		require.NoError(t, err)

		testCases := []struct {
			name   string
			input  string
			expect []string
		}{
			{
				"unicode field with double-escaped internal quote",
				`"André""s",plain`,
				[]string{`"André""s"`, `plain`},
			},
			{
				"CJK field",
				`"日本語""test","next"`,
				[]string{`"日本語""test"`, `"next"`},
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				result, err := s.Split(tc.input)
				require.NoError(t, err)
				require.Equal(t, tc.expect, result)
			})
		}
	})

	t.Run("UnescapeQuotes dequotes unicode fields", func(t *testing.T) {
		s, err := NewSplitter(',', DoubleQuotesDoubleEscaped)
		require.NoError(t, err)
		s.AddDefaultOptions(UnescapeQuotes)

		testCases := []struct {
			name   string
			input  string
			expect []string
		}{
			{
				"simple unicode field — outer quotes stripped",
				`"André","São Paulo"`,
				[]string{`André`, `São Paulo`},
			},
			{
				"double-escaped internal quote inside unicode field",
				// "André""s" → André"s  (the "" is the escaped form of a single ")
				`"André""s",plain`,
				[]string{`André"s`, `plain`},
			},
			{
				"CJK with double-escaped quote",
				`"日本語""test","中文"`,
				[]string{`日本語"test`, `中文`},
			},
			{
				"emoji field",
				`"hello 😀","next"`,
				[]string{`hello 😀`, `next`},
			},
			{
				"unquoted unicode field is returned as-is",
				`café,plain`,
				[]string{`café`, `plain`},
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				result, err := s.Split(tc.input)
				require.NoError(t, err)
				require.Equal(t, tc.expect, result)
			})
		}
	})
}

// TestUnicode_SingleQuoteDequote tests UnescapeQuotes with single-quote enclosures
// and Unicode content (single quotes are configured in the real pipeline).
func TestUnicode_SingleQuoteDequote(t *testing.T) {
	s, err := NewSplitter(',', SingleQuotesBackSlashEscaped)
	require.NoError(t, err)
	s.AddDefaultOptions(UnescapeQuotes, TrimSpaces)

	testCases := []struct {
		name   string
		input  string
		expect []string
	}{
		{
			"unicode in single-quoted field",
			`'André','São Paulo'`,
			[]string{`André`, `São Paulo`},
		},
		{
			"single-quoted field with comma and unicode",
			`'café, grande',plain`,
			[]string{`café, grande`, `plain`},
		},
		{
			"backslash-escaped single quote inside unicode field",
			`'André\'s',plain`,
			[]string{`André's`, `plain`},
		},
		{
			"CJK in single quotes",
			`'日本語,中文','next'`,
			[]string{`日本語,中文`, `next`},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := s.Split(tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.expect, result)
		})
	}
}

// TestUnicode_BacktickDequote tests UnescapeQuotes with backtick enclosures
// and Unicode content (backticks are configured in the real pipeline).
func TestUnicode_BacktickDequote(t *testing.T) {
	s, err := NewSplitter(',', SingleInvertedQuotesBackSlashEscaped)
	require.NoError(t, err)
	s.AddDefaultOptions(UnescapeQuotes, TrimSpaces)

	testCases := []struct {
		name   string
		input  string
		expect []string
	}{
		{
			"unicode in backtick-quoted field",
			"`André`,`São Paulo`",
			[]string{`André`, `São Paulo`},
		},
		{
			"backtick-quoted field with comma and unicode",
			"`café, grande`,plain",
			[]string{`café, grande`, `plain`},
		},
		{
			"CJK in backticks",
			"`日本語,中文`,`next`",
			[]string{`日本語,中文`, `next`},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := s.Split(tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.expect, result)
		})
	}
}

// TestUnicode_PipelineCombination exercises the exact splitter configuration
// used in splitting.go: double + single + backtick quotes (all backslash-escaped)
// with UnescapeQuotes + TrimSpaces, on Unicode content.
func TestUnicode_PipelineCombination(t *testing.T) {
	s, err := NewSplitter(',',
		DoubleQuotesBackSlashEscaped,
		SingleQuotesBackSlashEscaped,
		SingleInvertedQuotesBackSlashEscaped,
	)
	require.NoError(t, err)
	s.AddDefaultOptions(UnescapeQuotes, TrimSpaces)

	testCases := []struct {
		name   string
		input  string
		expect []string
	}{
		{
			"double-quoted unicode fields",
			`"André","São Paulo","日本語"`,
			[]string{`André`, `São Paulo`, `日本語`},
		},
		{
			"single-quoted unicode fields",
			`'André','São Paulo','日本語'`,
			[]string{`André`, `São Paulo`, `日本語`},
		},
		{
			"backtick-quoted unicode fields",
			"`André`,`São Paulo`,`日本語`",
			[]string{`André`, `São Paulo`, `日本語`},
		},
		{
			"mixed quote styles with unicode",
			`"André",'São Paulo',` + "`日本語`",
			[]string{`André`, `São Paulo`, `日本語`},
		},
		{
			"unquoted unicode field alongside quoted",
			`André,"São Paulo",日本語`,
			[]string{`André`, `São Paulo`, `日本語`},
		},
		{
			"escaped quote inside unicode field",
			`"André\"s name",'São Paulo\'s',plain`,
			[]string{`André"s name`, `São Paulo's`, `plain`},
		},
		{
			"unicode field with embedded comma in quotes",
			`"café, grande",'São, Paulo',日本語`,
			[]string{`café, grande`, `São, Paulo`, `日本語`},
		},
		{
			"trim spaces around unicode",
			` "André" , 'São Paulo' , 日本語 `,
			[]string{`André`, `São Paulo`, `日本語`},
		},
		{
			"CJK with embedded separators in all quote styles",
			`"日本語,テスト",'中文,测试',` + "`한국어,테스트`",
			[]string{`日本語,テスト`, `中文,测试`, `한국어,테스트`},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := s.Split(tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.expect, result)
		})
	}
}

func TestUnicode_InvalidUTF8(t *testing.T) {
	got, err := MustCreateSplitter(',').Split("a\xff\xfe,b")
	require.NoError(t, err)
	require.Equal(t, []string{"a��", "b"}, got)
}

func TestUnicode_CustomRunesAndPositions(t *testing.T) {
	escaped := MustMakeEscapable(&Enclosure{Start: '「', End: '」', IsQuote: true}, '¥')
	doubled := MustMakeEscapable(&Enclosure{Start: '«', End: '«', IsQuote: true}, '«')
	bracket := MustMakeEscapable(&Enclosure{Start: '（', End: '）'}, '¥')
	s := MustCreateSplitter('；', escaped, doubled, bracket)
	info := &infoCapture{}
	got, err := s.Split("前；「中¥」；文」；«あ««い»«；¥（後¥）", info, UnescapeQuotes)
	require.NoError(t, err)
	require.Equal(t, []string{"前", "中」；文", "あ«い»", "¥（後¥）"}, got)
	require.Equal(t, []int{0, 2, 10, 18}, info.startPositions)
	require.Equal(t, []int{0, 8, 16, 22}, info.endPositions)

	_, err = s.Split("前；「未")
	var splitErr SplittingError
	require.ErrorAs(t, err, &splitErr)
	require.Equal(t, Unclosed, splitErr.Type())
	require.Equal(t, 2, splitErr.Position())
}

func TestSplitRetainsResultsAndOptionParts(t *testing.T) {
	s := MustCreateSplitter(',', DoubleQuotes)
	option := &retainParts{}
	first, err := s.Split(`"first",second`, option)
	require.NoError(t, err)
	next, err := s.Split("new,values")
	require.NoError(t, err)
	require.Equal(t, []string{"new", "values"}, next)
	require.Equal(t, []string{`"first"`, "second"}, first)
	require.Equal(t, `"first"`, option.parts[0][0].String())
	require.Equal(t, "first", option.parts[0][0].UnEscaped())
	require.Equal(t, "second", option.parts[1][0].String())
}

type retainParts struct {
	parts [][]SubPart
}

func (o *retainParts) Apply(value string, _, _, _, _ int, _ bool, parts ...SubPart) (string, bool, error) {
	o.parts = append(o.parts, parts)
	return value, true, nil
}
