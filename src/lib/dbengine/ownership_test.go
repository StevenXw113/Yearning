package dbengine

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestHostDoesNotImportBusinessDatasourceClients(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			name, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			for _, prefix := range []string{"engine/mongoconn", "engine/redisconn", "engine/postgresconn", "github.com/apache/thrift", "github.com/jackc/pgx", "github.com/redis/go-redis", "github.com/github/gh-ost", "go.mongodb.org/mongo-driver/v2/mongo"} {
				if strings.HasPrefix(name, prefix) {
					t.Errorf("host production code imports a native business datasource client: %s: %s", path, name)
				}
			}
			if name == "github.com/go-sql-driver/mysql" && path != filepath.Join(root, "model", "db.go") {
				t.Errorf("native MySQL import outside platform metadata connection: %s", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
