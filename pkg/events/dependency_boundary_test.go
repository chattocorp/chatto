package events_test

import (
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
)

const frameworkImportPath = "github.com/chattocorp/chatto/pkg/events"

func TestPackageDependenciesArePortable(t *testing.T) {
	directory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	packages, err := parser.ParseDir(token.NewFileSet(), directory, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}

	for _, pkg := range packages {
		for sourceName, source := range pkg.Files {
			isTest := strings.HasSuffix(sourceName, "_test.go")
			for _, spec := range source.Imports {
				importPath, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					t.Fatalf("%s: decode import path: %v", sourceName, err)
				}
				if isStandardLibraryImport(importPath, directory) ||
					isNATSImport(importPath) ||
					isApprovedFrameworkImport(importPath) ||
					isTest && (isNATSServerImport(importPath) ||
						importPath == frameworkImportPath) {
					continue
				}
				t.Errorf("%s imports non-portable dependency %q", sourceName, importPath)
			}
		}
	}
}

// The utility subpackages must not depend on this package, NATS, or any other
// module, so applications can use them without these dependencies. They can
// share internal helpers that follow the same rule.
func TestUtilityPackagesImportOnlyStandardLibrary(t *testing.T) {
	for _, directory := range []string{"intern", "table", "internal/memsize"} {
		imported, err := build.Default.ImportDir(directory, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, importPath := range imported.Imports {
			if !isStandardLibraryImport(importPath, directory) && importPath != frameworkImportPath+"/internal/memsize" {
				t.Errorf("%s imports unapproved package %q", directory, importPath)
			}
		}
	}
}

func isApprovedFrameworkImport(importPath string) bool {
	return importPath == "github.com/jellydator/ttlcache/v3" ||
		strings.HasPrefix(importPath, "github.com/jellydator/ttlcache/v3/") ||
		importPath == "golang.org/x/sync/errgroup"
}

func TestFrameworkConsumerUsesOnlyPublicFrameworkPackage(t *testing.T) {
	source, err := parser.ParseFile(
		token.NewFileSet(),
		"framework_consumer_test.go",
		nil,
		parser.ImportsOnly,
	)
	if err != nil {
		t.Fatal(err)
	}
	if source.Name.Name != "events_test" {
		t.Fatalf(
			"framework consumer package = %q, want external package %q",
			source.Name.Name,
			"events_test",
		)
	}

	importsFramework := false
	for _, spec := range source.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			t.Fatalf("decode import path: %v", err)
		}
		if importPath == frameworkImportPath {
			importsFramework = true
		}
		if strings.HasPrefix(importPath, "github.com/chattocorp/chatto/") &&
			importPath != frameworkImportPath {
			t.Errorf("external consumer imports repository package %q", importPath)
		}
	}
	if !importsFramework {
		t.Error("external consumer does not import the public events package")
	}
}

func isStandardLibraryImport(importPath, sourceDirectory string) bool {
	pkg, err := build.Default.Import(importPath, sourceDirectory, build.FindOnly)
	return err == nil && pkg.Goroot
}

func isNATSImport(importPath string) bool {
	return importPath == "github.com/nats-io/nats.go" ||
		strings.HasPrefix(importPath, "github.com/nats-io/nats.go/")
}

func isNATSServerImport(importPath string) bool {
	return importPath == "github.com/nats-io/nats-server/v2" ||
		strings.HasPrefix(importPath, "github.com/nats-io/nats-server/v2/")
}
