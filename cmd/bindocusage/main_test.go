package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttproud/goldentest"
)

var goldenOpts goldentest.Options

func init() {
	goldenOpts.RegisterFlags(flag.CommandLine)
}

const longSource = `// Binary mkrefset builds reference sets from multiple upstream sources and
// emits deterministic output artifacts for downstream tooling.
//
// # Workflow
//
// Provide one or more input paths followed by output flags.  Repeated passes
// produce identical outputs across runs when inputs are unchanged.
//
// [binary documentation comment]: https://go.dev/doc/comment#cmd
package main

` + "//" + `go:generate bindocusage

func main() {}
`

const shortSource = `// Binary tiny runs.
package main

func main() {}
`

func writeFile(tb testing.TB, path, content string) {
	tb.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		tb.Fatalf("mkdir %q: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		tb.Fatalf("write %q: %v", path, err)
	}
}

func chdirTemp(tb testing.TB) (origDir, tempDir string) {
	tb.Helper()
	orig, err := os.Getwd()
	if err != nil {
		tb.Fatalf("getwd: %v", err)
	}
	dir := tb.TempDir()
	if err := os.Chdir(dir); err != nil {
		tb.Fatalf("chdir %q: %v", dir, err)
	}
	tb.Cleanup(func() {
		if err := os.Chdir(orig); err != nil {
			tb.Fatalf("restore cwd %q: %v", orig, err)
		}
	})
	return orig, dir
}

func TestRunGOFILECompressed(t *testing.T) {
	orig, dir := chdirTemp(t)
	writeFile(t, filepath.Join(dir, "main.go"), longSource)

	var stderr bytes.Buffer
	if err := run(&stderr, nil, "main.go"); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "main_bindocusage.go"))
	if err != nil {
		t.Fatalf("reading generated file: %v", err)
	}
	if diff := goldentest.DiffString(t, string(got), filepath.Join(orig, "testdata/long_gzip.golden"), &goldenOpts); diff != "" {
		t.Errorf("generated file diff (-want, +got):\n%s", diff)
	}
}

func TestRunShortCommentFallsBackToPlain(t *testing.T) {
	orig, dir := chdirTemp(t)
	writeFile(t, filepath.Join(dir, "main.go"), shortSource)

	var stderr bytes.Buffer
	if err := run(&stderr, nil, "main.go"); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "main_bindocusage.go"))
	if err != nil {
		t.Fatalf("reading generated file: %v", err)
	}
	if diff := goldentest.DiffString(t, string(got), filepath.Join(orig, "testdata/short_plain.golden"), &goldenOpts); diff != "" {
		t.Errorf("generated file diff (-want, +got):\n%s", diff)
	}
}

func TestRunCompressFalseCustomVarAndOutput(t *testing.T) {
	orig, dir := chdirTemp(t)
	writeFile(t, filepath.Join(dir, "main.go"), longSource)

	var stderr bytes.Buffer
	args := []string{"-compress=false", "-var=customUsageDoc", "-output=custom_gen.go"}
	if err := run(&stderr, args, "main.go"); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "custom_gen.go"))
	if err != nil {
		t.Fatalf("reading generated file: %v", err)
	}
	if diff := goldentest.DiffString(t, string(got), filepath.Join(orig, "testdata/long_plain_custom.golden"), &goldenOpts); diff != "" {
		t.Errorf("generated file diff (-want, +got):\n%s", diff)
	}
}

func TestRunGOFILEFallsBackToPackageDoc(t *testing.T) {
	_, dir := chdirTemp(t)
	writeFile(t, filepath.Join(dir, "main.go"), "package main\n\n"+"//"+"go:generate bindocusage\n\nfunc main() {}\n")
	writeFile(t, filepath.Join(dir, "doc.go"), shortSource)
	writeFile(t, filepath.Join(dir, "main_test.go"), "// Package test comment should be ignored.\npackage main\n")

	var stderr bytes.Buffer
	if err := run(&stderr, nil, "main.go"); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "doc_bindocusage.go")); err != nil {
		t.Fatalf("expected doc_bindocusage.go from fallback: %v", err)
	}

	// Re-running after doc_bindocusage.go already exists must ignore the
	// generated file.
	if err := run(&stderr, nil, "main.go"); err != nil {
		t.Fatalf("second run() error = %v", err)
	}
}

func TestRunExplicitDirAndFiles(t *testing.T) {
	t.Run("directory_arg", func(t *testing.T) {
		_, root := chdirTemp(t)
		sub := filepath.Join(root, "cmdpkg")
		writeFile(t, filepath.Join(sub, "doc.go"), shortSource)

		var stderr bytes.Buffer
		if err := run(&stderr, []string{sub}, ""); err != nil {
			t.Fatalf("run(dir) error = %v", err)
		}
		if _, err := os.Stat(filepath.Join(sub, "doc_bindocusage.go")); err != nil {
			t.Fatalf("expected doc_bindocusage.go: %v", err)
		}
	})

	t.Run("file_args", func(t *testing.T) {
		_, dir := chdirTemp(t)
		writeFile(t, filepath.Join(dir, "a.go"), "package main\nfunc helper() {}\n")
		writeFile(t, filepath.Join(dir, "b.go"), shortSource)

		var stderr bytes.Buffer
		if err := run(&stderr, []string{"a.go", "b.go"}, ""); err != nil {
			t.Fatalf("run(files) error = %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "b_bindocusage.go")); err != nil {
			t.Fatalf("expected b_bindocusage.go: %v", err)
		}
	})
}

func TestRunBuildTags(t *testing.T) {
	_, dir := chdirTemp(t)
	writeFile(t, filepath.Join(dir, "prod.go"), "//go:build prod\n\n// Binary prod runs production.\npackage main\n")
	writeFile(t, filepath.Join(dir, "dev.go"), "//go:build !prod\n\n// Binary dev runs development.\npackage main\n")

	var stderr bytes.Buffer
	if err := run(&stderr, []string{"-tags=prod"}, ""); err != nil {
		t.Fatalf("run(-tags=prod) error = %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "prod_bindocusage.go"))
	if err != nil {
		t.Fatalf("reading prod_bindocusage.go: %v", err)
	}
	if !strings.Contains(string(got), "Binary prod runs production.") {
		t.Fatalf("generated file = %q, want production doc", string(got))
	}
}

func TestRunDeterminism(t *testing.T) {
	_, dir := chdirTemp(t)
	writeFile(t, filepath.Join(dir, "main.go"), longSource)

	var stderr bytes.Buffer
	if err := run(&stderr, nil, "main.go"); err != nil {
		t.Fatalf("first run() error = %v", err)
	}
	first, err := os.ReadFile(filepath.Join(dir, "main_bindocusage.go"))
	if err != nil {
		t.Fatalf("reading first output: %v", err)
	}

	if err := run(&stderr, nil, "main.go"); err != nil {
		t.Fatalf("second run() error = %v", err)
	}
	second, err := os.ReadFile(filepath.Join(dir, "main_bindocusage.go"))
	if err != nil {
		t.Fatalf("reading second output: %v", err)
	}

	if !bytes.Equal(first, second) {
		t.Fatalf("non-deterministic output across runs:\nfirst:\n%s\nsecond:\n%s", first, second)
	}
}

func TestRunErrors(t *testing.T) {
	t.Run("no_doc_comment", func(t *testing.T) {
		_, dir := chdirTemp(t)
		writeFile(t, filepath.Join(dir, "main.go"), "package main\nfunc main() {}\n")

		var stderr bytes.Buffer
		err := run(&stderr, nil, "main.go")
		if !errors.Is(err, errNoDocComment) {
			t.Fatalf("run() error = %v, want %v", err, errNoDocComment)
		}
	})

	t.Run("ambiguous_package_doc_comments", func(t *testing.T) {
		_, dir := chdirTemp(t)
		writeFile(t, filepath.Join(dir, "a.go"), "// Binary one.\npackage main\n")
		writeFile(t, filepath.Join(dir, "b.go"), "// Binary two.\npackage main\n")

		var stderr bytes.Buffer
		err := run(&stderr, nil, "")
		var multiErr *multipleDocsError
		if !errors.As(err, &multiErr) {
			t.Fatalf("run() error = %v, want *multipleDocsError", err)
		}
		if len(multiErr.files) != 2 || multiErr.files[0] != "a.go" || multiErr.files[1] != "b.go" {
			t.Fatalf("multipleDocsError.files = %v, want [a.go b.go]", multiErr.files)
		}
	})

	t.Run("invalid_var_name", func(t *testing.T) {
		_, dir := chdirTemp(t)
		writeFile(t, filepath.Join(dir, "main.go"), shortSource)

		for _, bad := range []string{"", "_", "123bad", "func", "a-b"} {
			var stderr bytes.Buffer
			err := run(&stderr, []string{"-var=" + bad}, "main.go")
			var varErr *invalidVarError
			if !errors.As(err, &varErr) || varErr.name != bad {
				t.Errorf("run(-var=%q) error = %v, want *invalidVarError(%q)", bad, err, bad)
			}
		}
	})

	t.Run("tags_with_explicit_files", func(t *testing.T) {
		_, dir := chdirTemp(t)
		writeFile(t, filepath.Join(dir, "main.go"), shortSource)

		var stderr bytes.Buffer
		err := run(&stderr, []string{"-tags=prod", "main.go"}, "")
		if !errors.Is(err, errTagsWithFiles) {
			t.Fatalf("run(-tags=prod main.go) error = %v, want %v", err, errTagsWithFiles)
		}
	})

	t.Run("mixed_packages", func(t *testing.T) {
		_, dir := chdirTemp(t)
		writeFile(t, filepath.Join(dir, "a.go"), "package alpha\n")
		writeFile(t, filepath.Join(dir, "b.go"), "// Binary beta.\npackage beta\n")

		var stderr bytes.Buffer
		err := run(&stderr, []string{"a.go", "b.go"}, "")
		var mixErr *mixedPackagesError
		if !errors.As(err, &mixErr) || mixErr.first != "alpha" || mixErr.second != "beta" {
			t.Fatalf("run() error = %v, want *mixedPackagesError(alpha, beta)", err)
		}
	})

	t.Run("help_flag", func(t *testing.T) {
		var stderr bytes.Buffer
		err := run(&stderr, []string{"-h"}, "")
		if !errors.Is(err, flag.ErrHelp) {
			t.Fatalf("run(-h) err = %v, want flag.ErrHelp", err)
		}
		if diff := goldentest.DiffString(t, stderr.String(), "testdata/help_usage.golden", &goldenOpts); diff != "" {
			t.Errorf("help stderr diff (-want, +got):\n%s", diff)
		}
	})
}

func TestEndToEndGoGenerate(t *testing.T) {
	pkgDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	repoRoot, err := filepath.Abs(filepath.Join(pkgDir, "../.."))
	if err != nil {
		t.Fatalf("abs repoRoot: %v", err)
	}

	binDir := t.TempDir()
	genBin := filepath.Join(binDir, "bindocusage")
	buildGen := exec.Command("go", "build", "-o", genBin, ".")
	if out, err := buildGen.CombinedOutput(); err != nil {
		t.Fatalf("building bindocusage CLI: %v\n%s", err, out)
	}

	appDir := t.TempDir()
	writeFile(t, filepath.Join(appDir, "go.mod"), fmt.Sprintf(
		"module example.com/sampleapp\n\ngo 1.24\n\nrequire github.com/matttproud/bindocusage v0.0.0\n\nreplace github.com/matttproud/bindocusage => %s\n",
		repoRoot,
	))
	writeFile(t, filepath.Join(appDir, "main.go"), `// Binary sampleapp demonstrates end-to-end generation and runtime rendering
// for binary documentation comments using go generate and flag.FlagSet.
//
// # Examples
//
// Run sampleapp with -h for raw usage text or -format for reflowed prose.
//
// [binary documentation comment]: https://go.dev/doc/comment#cmd
package main

` + "//" + `go:generate bindocusage

import (
	"errors"
	"flag"
	"os"
)

func main() {
	fs := flag.NewFlagSet("sampleapp", flag.ContinueOnError)
	formatted := fs.Bool("format", false, "write godoc-formatted documentation")
	fs.Usage = binDoc.UsageFunc(os.Stderr, fs)
	if err := fs.Parse(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(2)
		}
		os.Exit(2)
	}
	if *formatted {
		_, _ = binDoc.WriteFormatted(os.Stdout, 50)
	}
}
`)

	envWithBin := append(os.Environ(), "PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	genCmd := exec.Command("go", "generate", "./...")
	genCmd.Dir = appDir
	genCmd.Env = envWithBin
	if out, err := genCmd.CombinedOutput(); err != nil {
		t.Fatalf("go generate ./... failed: %v\n%s", err, out)
	}

	appBin := filepath.Join(appDir, "sampleapp")
	buildApp := exec.Command("go", "build", "-mod=mod", "-o", appBin, ".")
	buildApp.Dir = appDir
	if out, err := buildApp.CombinedOutput(); err != nil {
		t.Fatalf("building sampleapp: %v\n%s", err, out)
	}

	var helpStdout, helpStderr bytes.Buffer
	helpCmd := exec.Command(appBin, "-h")
	helpCmd.Stdout = &helpStdout
	helpCmd.Stderr = &helpStderr
	if err := helpCmd.Run(); err == nil {
		t.Fatal("sampleapp -h exited 0, want non-zero exit")
	}
	if diff := goldentest.DiffString(t, helpStderr.String(), filepath.Join(pkgDir, "testdata/e2e_usage.golden"), &goldenOpts); diff != "" {
		t.Errorf("sampleapp -h stderr diff (-want, +got):\n%s", diff)
	}

	fmtCmd := exec.Command(appBin, "-format")
	fmtOut, err := fmtCmd.Output()
	if err != nil {
		t.Fatalf("sampleapp -format failed: %v", err)
	}
	if diff := goldentest.DiffString(t, string(fmtOut), filepath.Join(pkgDir, "testdata/e2e_formatted.golden"), &goldenOpts); diff != "" {
		t.Errorf("sampleapp -format stdout diff (-want, +got):\n%s", diff)
	}
}
