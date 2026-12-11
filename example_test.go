package bindocusage_test

import (
	"flag"
	"os"

	"github.com/matttproud/bindocusage"
)

func ExampleDoc_UsageFunc() {
	doc := bindocusage.NewPlain("Binary demo greets users.\n")

	fs := flag.NewFlagSet("demo", flag.ContinueOnError)
	fs.String("name", "world", "recipient name")
	fs.Usage = doc.UsageFunc(os.Stdout, fs)

	fs.Usage()
	// Output:
	// Binary demo greets users.
	//
	//   -name string
	//     	recipient name (default "world")
}

func ExampleDoc_FormattedUsageFunc() {
	doc := bindocusage.NewPlain("Binary demo formats long documentation comments cleanly at a chosen column width.\n")

	fs := flag.NewFlagSet("demo", flag.ContinueOnError)
	fs.Bool("verbose", false, "enable verbose logging")
	fs.Usage = doc.FormattedUsageFunc(os.Stdout, fs, 45)

	fs.Usage()
	// Output:
	// Binary demo formats long documentation
	// comments cleanly at a chosen column width.
	//
	//   -verbose
	//     	enable verbose logging
}

func ExampleDoc_WriteTo() {
	doc := bindocusage.NewPlain("Binary demo writes directly to any writer.\n")
	_, _ = doc.WriteTo(os.Stdout)
	// Output:
	// Binary demo writes directly to any writer.
}
