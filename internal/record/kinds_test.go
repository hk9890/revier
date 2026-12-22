package record_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// docs/MONITORING.md sends a reader to the comment of a Kind constant for the
// meaning of a line, so a constant without one is a line nobody can read.
func TestEveryKindHasAComment(t *testing.T) {
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	kinds := 0
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		all, bare := kindConstants(file)
		kinds += len(all)
		for _, kind := range bare {
			t.Errorf("%s in %s has no comment that says \"%s is ...\": say there when the line is written "+
				"and which fields it carries, in its own comment or in the one it shares with the constant above "+
				"(docs/REVIEWING.md, the call-site comment rule)", kind, name, kind)
		}
	}
	if kinds == 0 {
		t.Error("no Kind constant found: the test reads the wrong files")
	}
}

func TestKindConstantsFindsABareOne(t *testing.T) {
	const pair = "// KindOpened is a thing opened. KindClosed\n// is one that is gone.\nKindOpened = \"opened\"\nKindClosed = \"closed\"\n"
	for _, tc := range []struct {
		name, decl string
		bare       []string
	}{
		{"a comment shared by a pair", "const (\n" + pair + ")", nil},
		{"a comment on a constant outside a block", "// KindGo is a press.\nconst KindGo = \"go\"", nil},
		{"a constant of another name", "const (\nByDid = \"did\"\n)", nil},
		{"a bare one after a pair", "const (\n" + pair + "KindBare = \"bare\"\n// KindGo is a press.\nKindGo = \"go\"\n)", []string{"KindBare"}},
		{"a bare one another comment mentions", "const (\n// KindGo is a press. A run is in KindRan.\nKindGo = \"go\"\nKindRan = \"ran\"\n)", []string{"KindRan"}},
		{"a comment on the block alone", "// The kinds a survey writes.\nconst (\nKindBare = \"bare\"\n)", []string{"KindBare"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := parser.ParseFile(token.NewFileSet(), "x.go", "package x\n\n"+tc.decl+"\n", parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			if _, bare := kindConstants(file); !slices.Equal(bare, tc.bare) {
				t.Errorf("bare = %q, want %q", bare, tc.bare)
			}
		})
	}
}

// kindConstants returns the Kind constants of a file, and those of them no
// comment explains: neither the constant's own nor, where it has none, the
// one above it in the block says "<name> is".
func kindConstants(file *ast.File) (all, bare []string) {
	for _, decl := range file.Decls {
		decl, ok := decl.(*ast.GenDecl)
		if !ok || decl.Tok != token.CONST {
			continue
		}
		var comment *ast.CommentGroup
		if !decl.Lparen.IsValid() {
			comment = decl.Doc
		}
		for _, spec := range decl.Specs {
			spec := spec.(*ast.ValueSpec)
			if spec.Doc != nil {
				comment = spec.Doc
			}
			for _, ident := range spec.Names {
				if !strings.HasPrefix(ident.Name, "Kind") {
					continue
				}
				all = append(all, ident.Name)
				if !regexp.MustCompile(`\b` + ident.Name + `\s+is\b`).MatchString(comment.Text()) {
					bare = append(bare, ident.Name)
				}
			}
		}
	}
	return all, bare
}
