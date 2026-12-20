// Command spacing separates adjacent declarations, including single-line
// functions which gofumpt permits on consecutive lines.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"log"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

func main() {
	write := flag.Bool("w", false, "insert missing blank lines")
	flag.Parse()
	if err := check(flag.Arg(0), *write); err != nil {
		log.Fatal(err)
	}
}

func check(root string, write bool) error {
	var config struct {
		Formatters struct {
			Exclusions struct {
				Paths []string
			}
		}
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close() //nolint:errcheck // Directory handle only, no writes to flush.
	data, err := dir.ReadFile(".golangci.yml")
	if err != nil {
		return err
	}
	if err := yaml.Unmarshal(data, &config); err != nil {
		return err
	}
	paths := config.Formatters.Exclusions.Paths
	if len(paths) == 0 {
		return fmt.Errorf("missing formatter exclusion paths")
	}
	ignored, err := regexp.Compile(strings.Join(paths, "|"))
	if err != nil {
		return err
	}
	return fs.WalkDir(dir.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && path != "." &&
			(strings.HasPrefix(entry.Name(), ".") || ignored.MatchString(path+"/")) {
			return fs.SkipDir
		}
		if !entry.Type().IsRegular() || !strings.HasSuffix(path, ".go") ||
			ignored.MatchString(path) {
			return nil
		}
		return spaceFile(dir, path, write)
	})
}

func spaceFile(dir *os.Root, path string, write bool) error {
	src, err := dir.ReadFile(path)
	if err != nil {
		return err
	}
	files := token.NewFileSet()
	file, err := parser.ParseFile(
		files,
		path,
		src,
		parser.ParseComments|parser.SkipObjectResolution,
	)
	if err != nil || ast.IsGenerated(file) {
		return err
	}
	var out bytes.Buffer
	start := 0
	for i, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || i == 0 {
			continue
		}
		pos := fn.Pos()
		if fn.Doc != nil {
			pos = fn.Doc.Pos()
		}
		line := files.PositionFor(pos, false)
		if line.Line != files.PositionFor(file.Decls[i-1].End(), false).Line+1 {
			continue
		}
		if !write {
			return fmt.Errorf("%s: add a blank line before %s", line, fn.Name)
		}
		out.Write(src[start:line.Offset])
		out.WriteByte('\n')
		start = line.Offset
	}
	if start == 0 {
		return nil
	}
	out.Write(src[start:])
	// Splitting an aligned group of one-line methods can leave extra spaces.
	formatted, err := format.Source(out.Bytes())
	if err != nil {
		return err
	}
	return dir.WriteFile(path, formatted, 0o600)
}
