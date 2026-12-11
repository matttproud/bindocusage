package bindocusage_test

import (
	"flag"
	"os"

	"github.com/matttproud/bindocusage"
)

func ExampleDoc_UsageFunc() {
	// Note: Most users of bindocusage would instead use the pattern of
	// //go:generate go tool bindocusage
	//
	// and then reference the generated binDoc variable.

	binDoc := bindocusage.NewPlain("Binary demo greets users.\n")

	fs := flag.NewFlagSet("demo", flag.ContinueOnError)
	fs.String("name", "world", "recipient name")
	fs.Usage = binDoc.UsageFunc(os.Stdout, fs)

	fs.Usage()
	// Output:
	// Binary demo greets users.
	//
	//   -name string
	//     	recipient name (default "world")
}

func ExampleDoc_FormattedUsageFunc() {
	// Note: Most users of bindocusage would instead use the pattern of
	// //go:generate go tool bindocusage
	//
	// and then reference the generated binDoc variable.

	binDoc := bindocusage.NewPlain("Binary demo formats long documentation comments cleanly at a chosen column width.\n")

	fs := flag.NewFlagSet("demo", flag.ContinueOnError)
	fs.Bool("verbose", false, "enable verbose logging")
	fs.Usage = binDoc.FormattedUsageFunc(os.Stdout, fs, 45)

	fs.Usage()
	// Output:
	// Binary demo formats long documentation
	// comments cleanly at a chosen column width.
	//
	//   -verbose
	//     	enable verbose logging
}
