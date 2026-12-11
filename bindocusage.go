// Package bindocusage provides runtime access to a Go binary's extracted
// [binary documentation comment] for printing usage text when a program needs
// to present its help text.
//
// [binary documentation comment]: https://go.dev/doc/comment#cmd
package bindocusage

import (
	"compress/gzip"
	"flag"
	"fmt"
	"go/doc/comment"
	"io"
	"strings"
	"sync"
)

// Doc holds an extracted [binary documentation comment].  The zero value is
// ready to use and represents empty documentation.
//
// [binary documentation comment]: https://go.dev/doc/comment#cmd
type Doc struct {
	plain string
	load  func() (string, error)
}

// NewPlain returns a [Doc] backed by the uncompressed documentation text.
func NewPlain(text string) Doc {
	return Doc{plain: text}
}

func loadGZIP(compressed string) func() (string, error) {
	return sync.OnceValues(func() (string, error) {
		zr, err := gzip.NewReader(strings.NewReader(compressed))
		if err != nil {
			return "", fmt.Errorf("bindocusage: opening gzip stream: %w", err)
		}
		defer zr.Close()

		data, err := io.ReadAll(zr)
		if err != nil {
			return "", fmt.Errorf("bindocusage: reading gzip stream: %w", err)
		}
		if err := zr.Close(); err != nil {
			return "", fmt.Errorf("bindocusage: closing gzip stream: %w", err)
		}
		return string(data), nil
	})
}

// NewGZIP returns a [Doc] backed by the gzip-compressed documentation bytes
// encoded in compressed.
func NewGZIP(compressed string) Doc {
	return Doc{load: loadGZIP(compressed)}
}

func (d *Doc) rawText() (string, error) {
	if d.load != nil {
		return d.load()
	}
	return d.plain, nil
}

func (d *Doc) formattedText(width int) (string, error) {
	raw, err := d.rawText()
	if err != nil {
		return "", err
	}
	if raw == "" {
		return "", nil
	}
	var parser comment.Parser
	parsed := parser.Parse(raw)
	printer := comment.Printer{TextWidth: width}
	return string(printer.Text(parsed)), nil
}

func writeAll(w io.Writer, s string) (int64, error) {
	n, err := io.WriteString(w, s)
	return int64(n), err
}

func writeUsageText(w io.Writer, fs *flag.FlagSet, text string) error {
	if fs == nil {
		fs = flag.CommandLine
	}
	if w == nil {
		w = fs.Output()
	}
	if text != "" {
		if _, err := io.WriteString(w, text); err != nil {
			return err
		}
		if !strings.HasSuffix(text, "\n") {
			if _, err := io.WriteString(w, "\n"); err != nil {
				return err
			}
		}
	}

	var hasFlags bool
	fs.VisitAll(func(*flag.Flag) {
		hasFlags = true
	})
	if !hasFlags {
		return nil
	}
	if text != "" {
		if _, err := io.WriteString(w, "\n"); err != nil {
			return err
		}
	}

	prev := fs.Output()
	if prev != w {
		fs.SetOutput(w)
		defer fs.SetOutput(prev)
	}
	fs.PrintDefaults()
	return nil
}

// String returns the raw extracted documentation text.  It implements
// [fmt.Stringer].
//
// String panics if d was created by [NewGZIP] with invalid compressed data.
func (d *Doc) String() string {
	s, err := d.rawText()
	if err != nil {
		panic(err)
	}
	return s
}

// WriteTo writes the raw extracted documentation text to w and returns the
// number of bytes written.  It implements [io.WriterTo].
func (d *Doc) WriteTo(w io.Writer) (int64, error) {
	s, err := d.rawText()
	if err != nil {
		return 0, err
	}
	return writeAll(w, s)
}

// Format renders the documentation text using [comment.Printer], wrapping prose
// lines to width Unicode code points.  A zero value width selects the
// formatter's default width (80 code points), and a negative width disables
// line wrapping altogether.
//
// Format panics if d was created by [NewGZIP] with invalid compressed data.
func (d *Doc) Format(width int) string {
	s, err := d.formattedText(width)
	if err != nil {
		panic(err)
	}
	return s
}

// WriteFormatted renders the documentation text using [comment.Printer],
// wrapping prose lines to width Unicode code points, writes the result to w,
// and returns the number of bytes written.  A zero value width selects the
// formatter's default width (80 code points), and a negative width disables
// line wrapping.
func (d *Doc) WriteFormatted(w io.Writer, width int) (int64, error) {
	s, err := d.formattedText(width)
	if err != nil {
		return 0, err
	}
	return writeAll(w, s)
}

// WriteUsage writes the raw documentation text followed by fs's flag defaults
// to w.  If fs is nil, [flag.CommandLine] is used.  If w is nil,
// [flag.FlagSet.Output] is used.
func (d *Doc) WriteUsage(w io.Writer, fs *flag.FlagSet) error {
	s, err := d.rawText()
	if err != nil {
		return err
	}
	return writeUsageText(w, fs, s)
}

func usageFunc(w io.Writer, fs *flag.FlagSet, load func() (string, error)) func() {
	return func() {
		s, err := load()
		if err != nil {
			panic(err)
		}
		_ = writeUsageText(w, fs, s)
	}
}

// UsageFunc returns a callback suitable for [flag.FlagSet.Usage] that writes
// the raw documentation text followed by fs's flag defaults to w.  If fs is
// nil, [flag.CommandLine] is used.  If w is nil, [flag.FlagSet.Output] is
// used.
//
// The returned function panics if d was created by [NewGZIP] with invalid
// compressed data.
func (d *Doc) UsageFunc(w io.Writer, fs *flag.FlagSet) func() {
	return usageFunc(w, fs, d.rawText)
}

// WriteFormattedUsage renders the documentation text using [comment.Printer]
// (wrapping prose lines to width Unicode code points) followed by fs's flag
// defaults to w.  A zero value width selects the formatter's default width
// (80 code points), and a negative width disables line wrapping.  If fs is nil,
// [flag.CommandLine] is used.  If w is nil, [flag.FlagSet.Output] is used.
func (d *Doc) WriteFormattedUsage(w io.Writer, fs *flag.FlagSet, width int) error {
	s, err := d.formattedText(width)
	if err != nil {
		return err
	}
	return writeUsageText(w, fs, s)
}

// FormattedUsageFunc returns a callback suitable for [flag.FlagSet.Usage] that
// writes the [comment.Printer]-formatted documentation text (wrapping prose
// lines to width Unicode code points) followed by fs's flag defaults to w.  A
// zero width selects the formatter's default width (80 code points), and a
// negative width disables line wrapping.  If fs is nil, [flag.CommandLine] is
// used.  If w is nil, [flag.FlagSet.Output] is used.
//
// The returned function panics if d was created by [NewGZIP] with invalid
// compressed data.
func (d *Doc) FormattedUsageFunc(w io.Writer, fs *flag.FlagSet, width int) func() {
	return usageFunc(w, fs, func() (string, error) {
		return d.formattedText(width)
	})
}
