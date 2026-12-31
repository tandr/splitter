// Copyright (c) 2026 SecuSolutions Ltd.

package splitter

import "testing"

// benchLines mirrors real-world pipeline input: mix of plain, quoted, Unicode, and escaped fields.
var benchLines = []string{
	`"André","São Paulo","日本語",plain,café,42`,
	`field1,field2,field3,field4,field5,field6`,
	`"quoted,one","quoted,two","quoted,three",plain,plain,plain`,
	`"with \"escape\"",normal,"日本語,テスト",résumé,hello,world`,
}

// BenchmarkSplit_PipelineConfig benchmarks the exact splitter configuration
// used in splitting.go: double+single+backtick quotes, UnescapeQuotes+TrimSpaces.
func BenchmarkSplit_PipelineConfig(b *testing.B) {
	s, _ := NewSplitter(',',
		DoubleQuotesBackSlashEscaped,
		SingleQuotesBackSlashEscaped,
		SingleInvertedQuotesBackSlashEscaped,
	)
	s.AddDefaultOptions(UnescapeQuotes, TrimSpaces)
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		for _, line := range benchLines {
			_, _ = s.Split(line)
		}
	}
}

// BenchmarkSplit_PlainASCII benchmarks the common case: pure ASCII, no quotes.
func BenchmarkSplit_PlainASCII(b *testing.B) {
	s, _ := NewSplitter(',',
		DoubleQuotesBackSlashEscaped,
		SingleQuotesBackSlashEscaped,
		SingleInvertedQuotesBackSlashEscaped,
	)
	s.AddDefaultOptions(UnescapeQuotes, TrimSpaces)
	line := `field1,field2,field3,field4,field5,field6,field7,field8,field9,field10`
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = s.Split(line)
	}
}

// BenchmarkSplit_Unicode benchmarks splitting lines with Unicode field content.
func BenchmarkSplit_Unicode(b *testing.B) {
	s, _ := NewSplitter(',',
		DoubleQuotesBackSlashEscaped,
		SingleQuotesBackSlashEscaped,
		SingleInvertedQuotesBackSlashEscaped,
	)
	s.AddDefaultOptions(UnescapeQuotes, TrimSpaces)
	line := `日本語,中文,한국어,André,São Paulo,Привет,日本語,中文,한국어,André`
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = s.Split(line)
	}
}
