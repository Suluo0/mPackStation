package task

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestTaskPersistenceBoundary(t *testing.T) {
	for _, directory := range []string{".", "../store"} {
		files, err := filepath.Glob(filepath.Join(directory, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("scan %s: %v", directory, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			checkTaskPersistenceSource(t, file, directory == ".")
		}
	}
}

func checkTaskPersistenceSource(t *testing.T, file string, taskPackage bool) {
	t.Helper()
	parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, imported := range parsed.Imports {
		path, _ := strconv.Unquote(imported.Path.Value)
		if taskPackage && (path == "database/sql" || strings.HasPrefix(path, "database/sql/") || path == "modernc.org/sqlite") {
			t.Errorf("%s must use the store task persistence port", file)
		}
		if !taskPackage && path == "mpackstation/internal/task" {
			t.Errorf("%s introduces a reverse dependency on task", file)
		}
	}
	if !taskPackage {
		return
	}
	ast.Inspect(parsed, func(node ast.Node) bool {
		selectExpr, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		switch selectExpr.Sel.Name {
		case "Exec", "ExecContext", "Query", "QueryContext", "QueryRow", "QueryRowContext", "BeginTx", "Prepare", "PrepareContext", "Stmt", "StmtContext":
			t.Errorf("%s executes SQL via %s", file, selectExpr.Sel.Name)
		}
		return true
	})
}
