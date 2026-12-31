// Modifications copyright (c) 2026 SecuSolutions Ltd.

package splitter

import (
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"
)

// Splitter is the actual splitter interface
type Splitter interface {
	// Split performs a split on the supplied string - returns the split parts and any error encountered
	//
	// If an error is returned, it will always be of type splittingError
	Split(s string, options ...Option) ([]string, error)
	// SplitInto appends the split fields to dst, growing it if needed.
	// Pass dst[:0] to reuse its capacity for a new result.
	// Options count only fields from input, excluding any existing entries in dst.
	// Returned fields may share the bytes of input, which must remain immutable.
	// On error it returns nil and a SplittingError. The existing entries in dst
	// are preserved, but unused capacity may have been overwritten.
	SplitInto(dst []string, input string, options ...Option) ([]string, error)
	// AddDefaultOptions adds default options for the splitter (other options can also be added when using Split)
	AddDefaultOptions(options ...Option) Splitter
}

// NewSplitter creates a new splitter
//
// the `separator` arg is the rune on which to split
//
// the optional `encs` varargs are the enclosures (e.g. brackets, quotes) to be taken into consideration when splitting
//
// An error is returned if any of enclosures specified match any other enclosure `Start`/`End`
func NewSplitter(separator rune, encs ...*Enclosure) (Splitter, error) {
	result := &splitter{
		separator:   separator,
		enclosures:  make([]*splitterEnclosure, 0, len(encs)),
		openers:     make(map[rune]*splitterEnclosure, len(encs)),
		closers:     make(map[rune]*splitterEnclosure, len(encs)),
		defOptions:  make([]Option, 0),
		seenOptions: map[Option]bool{},
	}
	result.registerSyntax(separator)
	for i, enc := range encs {
		if enc != nil {
			if _, exists := result.openers[enc.Start]; exists {
				return nil, fmt.Errorf("existing start encloser ('%s' in Enclosure[%d])", string(enc.Start), i+1)
			}
			if _, exists := result.closers[enc.End]; exists {
				return nil, fmt.Errorf("existing end encloser ('%s' in Enclosure[%d])", string(enc.End), i+1)
			}
			cEnc := &splitterEnclosure{Enclosure: enc.clone()}
			if enc.isEscapable() {
				cEnc.escapeSequence = string(enc.Escape) + string(enc.End)
				cEnc.endString = string(enc.End)
			}
			result.openers[enc.Start] = cEnc
			result.closers[enc.End] = cEnc
			result.enclosures = append(result.enclosures, cEnc)
			result.registerSyntax(enc.Start)
			result.registerSyntax(enc.End)
		}
	}
	return result, nil
}

// MustCreateSplitter is the same as NewSplitter, except that it panics in case of error
func MustCreateSplitter(separator rune, encs ...*Enclosure) Splitter {
	if s, err := NewSplitter(separator, encs...); err != nil {
		panic(err)
	} else {
		return s
	}
}

type splitter struct {
	separator   rune
	enclosures  []*splitterEnclosure
	openers     map[rune]*splitterEnclosure
	closers     map[rune]*splitterEnclosure
	defOptions  []Option
	seenOptions map[Option]bool
	asciiSyntax [utf8.RuneSelf]bool
	nonASCII    bool
}

func (s *splitter) registerSyntax(r rune) {
	if r >= 0 && r < utf8.RuneSelf {
		s.asciiSyntax[r] = true
	} else {
		s.nonASCII = true
	}
}

func (s *splitter) Split(str string, options ...Option) ([]string, error) {
	ctx := s.splitContext(str, options)
	defer ctx.release()
	if err := ctx.split(&ctx.captured, true); err != nil {
		return nil, err
	}
	// Split results can outlive the pooled scratch space.
	return append(make([]string, 0, len(ctx.captured)), ctx.captured...), nil
}

func (s *splitter) SplitInto(dst []string, input string, options ...Option) ([]string, error) {
	ctx := s.splitContext(input, options)
	defer ctx.release()
	if err := ctx.split(&dst, false); err != nil {
		return nil, err
	}
	return dst, nil
}

func (s *splitter) splitContext(input string, options []Option) *splitterContext {
	ctx := splitterContexts.Get().(*splitterContext)
	ctx.start(input, s, s.mergeOptions(options))
	return ctx
}

func (s *splitter) AddDefaultOptions(options ...Option) Splitter {
	for _, opt := range options {
		if opt != nil && !s.seenOptions[opt] {
			s.defOptions = append(s.defOptions, opt)
			s.seenOptions[opt] = true
		}
	}
	return s
}

func (s *splitter) mergeOptions(addOpts []Option) []Option {
	addLen := len(addOpts)
	defLen := len(s.defOptions)
	if addLen == 0 {
		return s.defOptions
	} else if defLen == 0 && addLen != 0 {
		result := make([]Option, 0, addLen)
		seen := map[Option]bool{}
		for _, opt := range addOpts {
			if opt != nil && !seen[opt] {
				result = append(result, opt)
			}
		}
		return result
	}
	result := make([]Option, 0, len(s.defOptions)+len(addOpts))
	result = append(result, s.defOptions...)
	seen := map[Option]bool{}
	for _, opt := range addOpts {
		if opt != nil && !seen[opt] && !s.seenOptions[opt] {
			result = append(result, opt)
			seen[opt] = true
		}
	}
	return result
}

type splitterEnclosure struct {
	Enclosure
	escapeSequence string
	endString      string
}

type openEnclosure struct {
	enc      *splitterEnclosure
	start    int
	position int
}

type splitterContext struct {
	splitter       *splitter
	options        []Option
	input          string
	pos            int // byte offset used to slice input
	position       int // rune offset exposed through options and errors
	width          int
	lastAt         int
	lastPosition   int
	totalRunes     int
	current        openEnclosure
	stack          []openEnclosure
	delims         []SubPart
	captured       []string
	skipped        int
	subSlab        [4]subPart
	subIdx         int
	retainSubParts bool
}

var splitterContexts = sync.Pool{New: func() any { return &splitterContext{} }}

func (ctx *splitterContext) start(input string, s *splitter, options []Option) {
	// Keep the same replacement behavior as converting the input to []rune.
	if !utf8.ValidString(input) {
		input = string([]rune(input))
	}
	ctx.input, ctx.splitter, ctx.options = input, s, options
	for _, option := range options {
		switch option.(type) {
		case *stripQuotes, *unescapeQuotes, *trim:
			// These built-in options only use parts during the call.
		default:
			ctx.totalRunes = utf8.RuneCountInString(input)
			ctx.retainSubParts = true
			return
		}
	}
}

func (ctx *splitterContext) release() {
	if ctx.retainSubParts {
		ctx.delims = nil
	}
	for i := range ctx.captured {
		ctx.captured[i] = ""
	}
	for i := range ctx.delims {
		ctx.delims[i] = nil
	}
	for i := range ctx.stack {
		ctx.stack[i] = openEnclosure{}
	}
	*ctx = splitterContext{
		stack:    ctx.stack[:0],
		delims:   ctx.delims[:0],
		captured: ctx.captured[:0],
	}
	splitterContexts.Put(ctx)
}

type splitOutput struct {
	fields      *[]string
	prefixLen   int
	cloneFields bool
}

func (ctx *splitterContext) split(dst *[]string, cloneFields bool) error {
	output := splitOutput{fields: dst, prefixLen: len(*dst), cloneFields: cloneFields}
	for ctx.pos < len(ctx.input) {
		r := rune(ctx.input[ctx.pos])
		ctx.width = 1
		if r >= utf8.RuneSelf {
			r, ctx.width = utf8.DecodeRuneInString(ctx.input[ctx.pos:])
		}
		if r < utf8.RuneSelf && ctx.splitter.asciiSyntax[r] || r >= utf8.RuneSelf && ctx.splitter.nonASCII {
			if err := ctx.consume(r, &output); err != nil {
				return err
			}
		}
		ctx.pos += ctx.width
		ctx.position++
	}
	if enc := ctx.current.enc; enc != nil {
		copy := enc.clone()
		return newSplittingError(Unclosed, ctx.current.position, enc.Start, &copy)
	}
	return ctx.purge(&output, true)
}

func (ctx *splitterContext) consume(r rune, output *splitOutput) error {
	if r == ctx.splitter.separator {
		if ctx.current.enc == nil {
			return ctx.purge(output, false)
		}
		return nil
	}
	if enc := ctx.current.enc; enc != nil && enc.IsQuote {
		if r == enc.End && !ctx.quoteEscaped(enc) {
			ctx.pop()
		}
		return nil
	}
	closer := ctx.splitter.closers[r]
	skipClose := ctx.bracketEscaped(closer)
	if enc := ctx.current.enc; enc != nil && r == enc.End && !skipClose {
		ctx.pop()
	} else if opener := ctx.splitter.openers[r]; opener != nil && !ctx.bracketEscaped(opener) {
		ctx.push(opener)
	} else if closer != nil && !skipClose {
		copy := closer.clone()
		return newSplittingError(Unopened, ctx.position, r, &copy)
	}
	return nil
}

func (ctx *splitterContext) quoteEscaped(enc *splitterEnclosure) bool {
	if enc.isDoubleEscaping() {
		if strings.HasPrefix(ctx.input[ctx.pos+ctx.width:], enc.endString) {
			ctx.pos += ctx.width
			ctx.position++
			return true
		}
		return false
	}
	if !enc.isEscapable() {
		return false
	}
	escaped := false
	for end := ctx.pos; end > ctx.current.start; {
		if enc.Escape < utf8.RuneSelf {
			if rune(ctx.input[end-1]) != enc.Escape {
				break
			}
			end--
		} else {
			r, width := utf8.DecodeLastRuneInString(ctx.input[:end])
			if r != enc.Escape {
				break
			}
			end -= width
		}
		// The opener itself cannot escape the closer.
		if end == ctx.current.start {
			break
		}
		escaped = !escaped
	}
	return escaped
}

func (ctx *splitterContext) bracketEscaped(enc *splitterEnclosure) bool {
	if enc == nil || !enc.isBracketEscapable() || ctx.pos == 0 {
		return false
	}
	if enc.Escape < utf8.RuneSelf {
		return rune(ctx.input[ctx.pos-1]) == enc.Escape
	}
	r, _ := utf8.DecodeLastRuneInString(ctx.input[:ctx.pos])
	return r == enc.Escape
}

func (ctx *splitterContext) purge(output *splitOutput, isLast bool) error {
	capture := ctx.input[ctx.lastAt:ctx.pos]
	if ctx.retainSubParts {
		// A custom option may keep the original field as well as its sub-parts.
		capture = strings.Clone(capture)
	}
	if len(ctx.options) != 0 {
		ctx.addFixed(ctx.pos, ctx.position)
	}
	addIt := true
	for _, option := range ctx.options {
		var err error
		capture, addIt, err = option.Apply(capture, ctx.lastPosition, ctx.totalRunes,
			len(*output.fields)-output.prefixLen, ctx.skipped, isLast, ctx.delims...)
		if err != nil {
			return asSplittingError(err, ctx.lastPosition)
		}
		if !addIt {
			break
		}
	}
	if addIt {
		if output.cloneFields && !ctx.retainSubParts {
			capture = strings.Clone(capture)
		}
		*output.fields = append(*output.fields, capture)
	} else {
		ctx.skipped++
	}
	ctx.lastAt = ctx.pos + ctx.width
	ctx.lastPosition = ctx.position + 1
	if ctx.retainSubParts {
		ctx.delims = nil
	} else {
		for i := range ctx.delims {
			ctx.delims[i] = nil
		}
		ctx.delims = ctx.delims[:0]
		ctx.subIdx = 0
	}
	return nil
}

func (ctx *splitterContext) push(enc *splitterEnclosure) {
	if ctx.current.enc != nil {
		ctx.stack = append(ctx.stack, ctx.current)
	}
	ctx.current = openEnclosure{enc: enc, start: ctx.pos, position: ctx.position}
}

func (ctx *splitterContext) pop() {
	if n := len(ctx.stack); n != 0 {
		ctx.current = ctx.stack[n-1]
		ctx.stack[n-1] = openEnclosure{}
		ctx.stack = ctx.stack[:n-1]
		return
	}
	if len(ctx.options) != 0 {
		ctx.addFixed(ctx.current.start, ctx.current.position)
		ctx.addPart(subPart{
			enc:      ctx.current.enc,
			input:    ctx.input,
			start:    ctx.current.start,
			end:      ctx.pos + ctx.width,
			openPos:  ctx.current.position,
			closePos: ctx.position,
		})
	}
	ctx.current = openEnclosure{}
}

var fixedEnclosure = &splitterEnclosure{}

func (ctx *splitterContext) addFixed(end, position int) {
	start, startPosition := ctx.lastAt, ctx.lastPosition
	if n := len(ctx.delims); n != 0 {
		last := ctx.delims[n-1].(*subPart)
		start, startPosition = last.end, last.closePos+1
	}
	if start < end {
		ctx.addPart(subPart{
			enc:      fixedEnclosure,
			input:    ctx.input,
			start:    start,
			end:      end,
			openPos:  startPosition,
			closePos: position - 1,
			fixed:    true,
		})
	}
}

func (ctx *splitterContext) addPart(part subPart) {
	if !ctx.retainSubParts && ctx.subIdx < len(ctx.subSlab) {
		slot := &ctx.subSlab[ctx.subIdx]
		*slot = part
		ctx.subIdx++
		ctx.delims = append(ctx.delims, slot)
		return
	}
	owned := part
	ctx.delims = append(ctx.delims, &owned)
}
