package bindocusage_test

import (
	"bytes"
	"compress/gzip"
	"flag"
	"io"
	"testing"

	"github.com/matttproud/bindocusage"
	"github.com/matttproud/goldentest"
)

var goldenOpts goldentest.Options

func init() {
	goldenOpts.RegisterFlags(flag.CommandLine)
}

const sampleDoc = `Binary demo reads a Go package comment and emits structured usage output for command line tools.

# Details

This follows the [binary documentation comment] convention.

	demo -flag=value

[binary documentation comment]: https://go.dev/doc/comment#cmd
`

func compressGZIP(tb testing.TB, s string) string {
	tb.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := io.WriteString(zw, s); err != nil {
		tb.Fatalf("writing gzip: %v", err)
	}
	if err := zw.Close(); err != nil {
		tb.Fatalf("closing gzip: %v", err)
	}
	return buf.String()
}

func newTestFlagSet() *flag.FlagSet {
	fs := flag.NewFlagSet("demo", flag.ContinueOnError)
	fs.Bool("verbose", false, "enable verbose logging")
	fs.String("output", "", "write output to `file`")
	return fs
}

func TestZeroDoc(t *testing.T) {
	var doc bindocusage.Doc

	if got := doc.String(); got != "" {
		t.Fatalf("Doc{}.String() = %q, want empty string", got)
	}
	if got := doc.Format(0); got != "" {
		t.Fatalf("Doc{}.Format(0) = %q, want empty string", got)
	}

	var buf bytes.Buffer
	n, err := doc.WriteTo(&buf)
	if err != nil || n != 0 || buf.String() != "" {
		t.Fatalf("Doc{}.WriteTo() = (%d, %v, %q), want (0, nil, \"\")", n, err, buf.String())
	}

	buf.Reset()
	n, err = doc.WriteFormatted(&buf, 40)
	if err != nil || n != 0 || buf.String() != "" {
		t.Fatalf("Doc{}.WriteFormatted() = (%d, %v, %q), want (0, nil, \"\")", n, err, buf.String())
	}
}

func TestNewPlainRawAccess(t *testing.T) {
	doc := bindocusage.NewPlain(sampleDoc)

	if got := doc.String(); got != sampleDoc {
		t.Fatalf("String() = %q, want %q", got, sampleDoc)
	}

	var buf bytes.Buffer
	n, err := doc.WriteTo(&buf)
	if err != nil {
		t.Fatalf("WriteTo() error = %v", err)
	}
	if n != int64(len(sampleDoc)) {
		t.Fatalf("WriteTo() bytes = %d, want %d", n, len(sampleDoc))
	}
	if buf.String() != sampleDoc {
		t.Fatalf("WriteTo() output = %q, want %q", buf.String(), sampleDoc)
	}
}

func TestFormatAndWriteFormatted(t *testing.T) {
	doc := bindocusage.NewGZIP(compressGZIP(t, sampleDoc))

	cases := []struct {
		name   string
		width  int
		golden string
	}{
		{name: "default_80", width: 0, golden: "testdata/format_default.golden"},
		{name: "width_40", width: 40, golden: "testdata/format_40.golden"},
		{name: "unwrapped", width: -1, golden: "testdata/format_unwrapped.golden"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotStr := doc.Format(tc.width)
			if diff := goldentest.DiffString(t, gotStr, tc.golden, &goldenOpts); diff != "" {
				t.Errorf("Format(%d) diff (-want, +got):\n%s", tc.width, diff)
			}

			var buf bytes.Buffer
			if _, err := doc.WriteFormatted(&buf, tc.width); err != nil {
				t.Fatalf("WriteFormatted(%d) error = %v", tc.width, err)
			}
			if diff := goldentest.DiffReader(t, &buf, tc.golden, &goldenOpts); diff != "" {
				t.Errorf("WriteFormatted(%d) diff (-want, +got):\n%s", tc.width, diff)
			}
		})
	}
}

func TestWhitespaceOnlyFormatsEmpty(t *testing.T) {
	doc := bindocusage.NewPlain("   \n\t\n")
	if got := doc.Format(80); got != "" {
		t.Fatalf("Format(80) = %q, want empty string", got)
	}
}

func TestWriteUsageAndUsageFunc(t *testing.T) {
	doc := bindocusage.NewGZIP(compressGZIP(t, sampleDoc))

	t.Run("raw_with_flags", func(t *testing.T) {
		fs := newTestFlagSet()
		var origOut bytes.Buffer
		fs.SetOutput(&origOut)

		var got bytes.Buffer
		if err := doc.WriteUsage(&got, fs); err != nil {
			t.Fatalf("WriteUsage() error = %v", err)
		}
		if fs.Output() != &origOut {
			t.Fatalf("fs.Output() was mutated by WriteUsage")
		}
		if diff := goldentest.DiffString(t, got.String(), "testdata/usage_raw_flags.golden", &goldenOpts); diff != "" {
			t.Errorf("WriteUsage() diff (-want, +got):\n%s", diff)
		}

		var viaFunc bytes.Buffer
		doc.UsageFunc(&viaFunc, fs)()
		if viaFunc.String() != got.String() {
			t.Errorf("UsageFunc() output = %q, want %q", viaFunc.String(), got.String())
		}
	})

	t.Run("formatted_with_flags", func(t *testing.T) {
		fs := newTestFlagSet()
		var got bytes.Buffer
		if err := doc.WriteFormattedUsage(&got, fs, 40); err != nil {
			t.Fatalf("WriteFormattedUsage() error = %v", err)
		}
		if diff := goldentest.DiffString(t, got.String(), "testdata/usage_formatted_40_flags.golden", &goldenOpts); diff != "" {
			t.Errorf("WriteFormattedUsage() diff (-want, +got):\n%s", diff)
		}
	})

	t.Run("raw_no_flags", func(t *testing.T) {
		fs := flag.NewFlagSet("empty", flag.ContinueOnError)
		var got bytes.Buffer
		if err := doc.WriteUsage(&got, fs); err != nil {
			t.Fatalf("WriteUsage() error = %v", err)
		}
		if diff := goldentest.DiffString(t, got.String(), "testdata/usage_raw_noflags.golden", &goldenOpts); diff != "" {
			t.Errorf("WriteUsage(no flags) diff (-want, +got):\n%s", diff)
		}
	})

	t.Run("missing_trailing_newline", func(t *testing.T) {
		short := bindocusage.NewPlain("Binary short runs quickly.")
		fs := flag.NewFlagSet("short", flag.ContinueOnError)
		fs.Bool("v", false, "verbose")
		var got bytes.Buffer
		if err := short.WriteUsage(&got, fs); err != nil {
			t.Fatalf("WriteUsage() error = %v", err)
		}
		if diff := goldentest.DiffString(t, got.String(), "testdata/usage_missing_newline.golden", &goldenOpts); diff != "" {
			t.Errorf("WriteUsage(missing newline) diff (-want, +got):\n%s", diff)
		}
	})

	t.Run("nil_writer_uses_flagset_output", func(t *testing.T) {
		fs := flag.NewFlagSet("nilw", flag.ContinueOnError)
		fs.Bool("x", false, "test flag")
		var out bytes.Buffer
		fs.SetOutput(&out)
		if err := doc.WriteUsage(nil, fs); err != nil {
			t.Fatalf("WriteUsage(nil, fs) error = %v", err)
		}
		if diff := goldentest.DiffString(t, out.String(), "testdata/usage_nil_writer.golden", &goldenOpts); diff != "" {
			t.Errorf("WriteUsage(nil, fs) diff (-want, +got):\n%s", diff)
		}
	})

	t.Run("nil_flagset_uses_commandline", func(t *testing.T) {
		origCmdLine := flag.CommandLine
		defer func() { flag.CommandLine = origCmdLine }()

		fs := flag.NewFlagSet("cmdline", flag.ContinueOnError)
		fs.Bool("flag", false, "command line flag")
		var out bytes.Buffer
		fs.SetOutput(&out)
		flag.CommandLine = fs

		short := bindocusage.NewPlain("Binary cmdline test.\n")
		if err := short.WriteUsage(nil, nil); err != nil {
			t.Fatalf("WriteUsage(nil, nil) error = %v", err)
		}
		if diff := goldentest.DiffString(t, out.String(), "testdata/usage_nil_flagset.golden", &goldenOpts); diff != "" {
			t.Errorf("WriteUsage(nil, nil) diff (-want, +got):\n%s", diff)
		}
	})
}
