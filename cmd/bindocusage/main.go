// Binary bindocusage extracts a Go package's [binary documentation comment]
// and generates a Go source file exposing it as a bindocusage.Doc value.
//
// Usage:
//
//	bindocusage [flags] [directory]
//	bindocusage [flags] files...
//
// When invoked via go generate without positional arguments, bindocusage checks
// $GOFILE first and falls back to scanning non-test Go files in the current
// directory when $GOFILE does not declare a package documentation comment.
//
// [binary documentation comment]: https://go.dev/doc/comment#cmd
package main

//go:generate go run .

import (
	"bytes"
	"compress/gzip"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/build"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const importPath = "github.com/matttproud/bindocusage"

var (
	errNoDocComment  = errors.New("no binary documentation comment found")
	errTagsWithFiles = errors.New("-tags applies only to directories, not explicit files")
)

type invalidVarError struct {
	name string
}

func (e *invalidVarError) Error() string {
	return fmt.Sprintf("invalid variable identifier %q", e.name)
}

type notFileError struct {
	path string
}

func (e *notFileError) Error() string {
	return fmt.Sprintf("expected file path, got directory %q", e.path)
}

type noGoFilesError struct {
	dir string
}

func (e *noGoFilesError) Error() string {
	return fmt.Sprintf("no matching Go source files in %q", e.dir)
}

type mixedPackagesError struct {
	first  string
	second string
}

func (e *mixedPackagesError) Error() string {
	return fmt.Sprintf("files span multiple packages: %s and %s", e.first, e.second)
}

type multipleDocsError struct {
	files []string
}

func (e *multipleDocsError) Error() string {
	return fmt.Sprintf("multiple files define a package documentation comment: %s", strings.Join(e.files, ", "))
}

type docCandidate struct {
	file string
	text string
}

func main() {
	err := run(os.Stderr, os.Args[1:], os.Getenv("GOFILE"))
	if err == nil {
		return
	}
	if errors.Is(err, flag.ErrHelp) {
		os.Exit(2)
	}
	fmt.Fprintf(os.Stderr, "bindocusage: %v\n", err)
	os.Exit(1)
}

func run(stderr io.Writer, args []string, envGoFile string) error {
	fs := flag.NewFlagSet("bindocusage", flag.ContinueOnError)
	fs.SetOutput(stderr)

	varName := fs.String("var", "binDoc", "generated package variable name")
	output := fs.String("output", "", "output file name; default <source>_bindocusage.go")
	compress := fs.Bool("compress", true, "gzip-compress documentation when smaller than raw text")
	buildTagsFlag := fs.String("tags", "", "comma-separated list of build tags to apply")

	fs.Usage = binDoc.FormattedUsageFunc(stderr, fs, 80)

	if err := fs.Parse(args); err != nil {
		return err
	}
	if !token.IsIdentifier(*varName) || *varName == "_" {
		return &invalidVarError{name: *varName}
	}

	buildTags := splitTags(*buildTagsFlag)
	pkgName, sourceFile, rawDoc, err := discoverSource(fs.Args(), envGoFile, buildTags)
	if err != nil {
		return err
	}

	src, err := renderSource(pkgName, *varName, rawDoc, *compress, args)
	if err != nil {
		return err
	}

	outPath := *output
	if outPath == "" {
		outPath = defaultOutputPath(sourceFile)
	}
	if err := os.WriteFile(outPath, src, 0o644); err != nil {
		return fmt.Errorf("writing %q: %w", outPath, err)
	}
	return nil
}

func splitTags(raw string) []string {
	if raw == "" {
		return nil
	}
	var tags []string
	for _, part := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			tags = append(tags, trimmed)
		}
	}
	return tags
}

func defaultOutputPath(sourceFile string) string {
	dir := filepath.Dir(sourceFile)
	base := strings.TrimSuffix(filepath.Base(sourceFile), ".go")
	return filepath.Join(dir, base+"_bindocusage.go")
}

func isDirectory(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	return info.IsDir(), nil
}

func discoverSource(posArgs []string, envGoFile string, buildTags []string) (pkgName, sourceFile, docText string, err error) {
	if len(posArgs) > 0 {
		if len(posArgs) == 1 {
			isDir, err := isDirectory(posArgs[0])
			if err != nil {
				return "", "", "", err
			}
			if isDir {
				return scanDir(posArgs[0], buildTags)
			}
		}
		if len(buildTags) > 0 {
			return "", "", "", errTagsWithFiles
		}
		for _, arg := range posArgs {
			isDir, err := isDirectory(arg)
			if err != nil {
				return "", "", "", err
			}
			if isDir {
				return "", "", "", &notFileError{path: arg}
			}
		}
		return extractFromFiles(posArgs)
	}

	if envGoFile != "" {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, envGoFile, nil, parser.PackageClauseOnly|parser.ParseComments)
		if err != nil {
			return "", "", "", fmt.Errorf("parsing %q: %w", envGoFile, err)
		}
		if !ast.IsGenerated(f) {
			if text := nonEmptyDocText(f); text != "" {
				return f.Name.Name, envGoFile, text, nil
			}
		}
	}

	return scanDir(".", buildTags)
}

func scanDir(dir string, buildTags []string) (pkgName, sourceFile, docText string, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", "", "", fmt.Errorf("reading directory %q: %w", dir, err)
	}

	buildCtx := build.Default
	buildCtx.BuildTags = append([]string(nil), buildTags...)

	var files []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		match, err := buildCtx.MatchFile(dir, name)
		if err != nil {
			return "", "", "", fmt.Errorf("matching %q: %w", filepath.Join(dir, name), err)
		}
		if match {
			files = append(files, filepath.Join(dir, name))
		}
	}
	if len(files) == 0 {
		return "", "", "", &noGoFilesError{dir: dir}
	}
	return extractFromFiles(files)
}

func extractFromFiles(files []string) (pkgName, sourceFile, docText string, err error) {
	fset := token.NewFileSet()
	var matches []docCandidate

	for _, path := range files {
		f, err := parser.ParseFile(fset, path, nil, parser.PackageClauseOnly|parser.ParseComments)
		if err != nil {
			return "", "", "", fmt.Errorf("parsing %q: %w", path, err)
		}
		if pkgName == "" {
			pkgName = f.Name.Name
		} else if f.Name.Name != pkgName {
			return "", "", "", &mixedPackagesError{first: pkgName, second: f.Name.Name}
		}
		if ast.IsGenerated(f) {
			continue
		}
		if text := nonEmptyDocText(f); text != "" {
			matches = append(matches, docCandidate{file: path, text: text})
		}
	}

	switch len(matches) {
	case 0:
		return "", "", "", errNoDocComment
	case 1:
		return pkgName, matches[0].file, matches[0].text, nil
	default:
		names := make([]string, len(matches))
		for i, m := range matches {
			names[i] = m.file
		}
		return "", "", "", &multipleDocsError{files: names}
	}
}

func nonEmptyDocText(f *ast.File) string {
	if f.Doc == nil {
		return ""
	}
	text := f.Doc.Text()
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return text
}

func compressGZIP(raw string) (string, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := io.WriteString(zw, raw); err != nil {
		return "", err
	}
	if err := zw.Close(); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func renderSource(pkgName, varName, rawDoc string, compress bool, args []string) ([]byte, error) {
	builder := "NewPlain"
	quotedPayload := strconv.Quote(rawDoc)
	if compress {
		gz, err := compressGZIP(rawDoc)
		if err != nil {
			return nil, fmt.Errorf("compressing documentation: %w", err)
		}
		if len(gz) < len(rawDoc) {
			builder = "NewGZIP"
			quotedPayload = strconv.QuoteToASCII(gz)
		}
	}

	cmd := "bindocusage"
	if len(args) > 0 {
		cmd += " " + strings.Join(args, " ")
	}

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "// Code generated by %q; DO NOT EDIT.\n\n", cmd)
	fmt.Fprintf(&buf, "package %s\n\n", pkgName)
	fmt.Fprintf(&buf, "import %q\n\n", importPath)
	fmt.Fprintf(&buf, "var %s = bindocusage.%s(%s)\n", varName, builder, quotedPayload)

	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("formatting generated source: %w", err)
	}
	return formatted, nil
}
