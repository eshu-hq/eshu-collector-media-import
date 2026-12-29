// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package collectormediaimport

import (
	goparser "go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

var gaSemverPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

func isForbiddenCoreModulePath(path string) bool {
	return path == "github.com/eshu-hq/eshu" || strings.HasPrefix(path, "github.com/eshu-hq/eshu/")
}

func isEshuModulePath(path string) bool {
	return strings.HasPrefix(path, "github.com/eshu-hq/eshu-")
}

func isForbiddenEshuVersion(modPath, version string) bool {
	if !isEshuModulePath(modPath) {
		return false
	}
	return !gaSemverPattern.MatchString(strings.TrimSpace(version))
}

func isForbiddenDatabaseDriverPath(path string) bool {
	for _, prefix := range []string{
		"github.com/jackc/pgx",
		"github.com/lib/pq",
		"github.com/neo4j/neo4j-go-driver",
		"github.com/mattn/go-sqlite3",
		"modernc.org/sqlite",
		"github.com/tree-sitter",
		"database/sql/driver",
	} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return strings.Contains(path, "doc"+"truth")
}

type goModRequire struct {
	Module  string
	Version string
}

func parseGoModRequires(raw string) []goModRequire {
	var out []goModRequire
	inRequireBlock := false
	for _, line := range strings.Split(raw, "\n") {
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = line[:idx]
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if inRequireBlock {
			if trimmed == ")" {
				inRequireBlock = false
				continue
			}
			fields := strings.Fields(trimmed)
			if len(fields) >= 2 {
				out = append(out, goModRequire{Module: fields[0], Version: fields[1]})
			}
			continue
		}
		if trimmed == "require (" {
			inRequireBlock = true
			continue
		}
		if strings.HasPrefix(trimmed, "require ") {
			fields := strings.Fields(strings.TrimPrefix(trimmed, "require "))
			if len(fields) >= 2 {
				out = append(out, goModRequire{Module: fields[0], Version: fields[1]})
			}
		}
	}
	return out
}

func TestNoCoreModuleImports(t *testing.T) {
	t.Parallel()

	t.Run("seeded_boundary_classifier", func(t *testing.T) {
		t.Parallel()

		const coreRoot = "github.com/eshu-hq/eshu"
		for _, forbidden := range []string{
			coreRoot,
			coreRoot + "/go",
			coreRoot + "/go/internal/collector/repo/git",
			coreRoot + "/go/internal/parser",
			coreRoot + "/go/internal/telemetry",
		} {
			if !isForbiddenCoreModulePath(forbidden) {
				t.Errorf("isForbiddenCoreModulePath(%q) = false, want true", forbidden)
			}
		}
		for _, allowed := range []string{
			"github.com/eshu-hq/eshu-collector-media-import",
			"github.com/eshu-hq/eshu-collector-media-import/internal/repo/git",
			"github.com/eshu-hq/eshu-parser/shared",
			"github.com/eshu-hq/eshu-sdk/collector",
			"github.com/eshu-hq/eshu-sdk/collector/stream",
			"github.com/eshu-hq/eshu-sdk/factschema",
			"github.com/eshu-hq/eshu-sdk/otel",
			"github.com/eshu-hq/eshu-sdk/parsercontract/pathrule",
			"github.com/eshu-hq/eshu-sdk/runtimecontract/scope",
			"go.opentelemetry.io/otel",
			"go.opentelemetry.io/otel/sdk/trace",
			"github.com/go-logr/logr",
		} {
			if isForbiddenCoreModulePath(allowed) {
				t.Errorf("isForbiddenCoreModulePath(%q) = true, want false", allowed)
			}
		}
	})

	t.Run("go_sources_have_zero_core_imports", func(t *testing.T) {
		t.Parallel()

		root, err := filepath.Abs(".")
		if err != nil {
			t.Fatalf("resolve repo root: %v", err)
		}

		fset := token.NewFileSet()
		var violations []string
		scanned := 0

		walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				switch entry.Name() {
				case ".git", "testdata", "vendor":
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") {
				return nil
			}
			file, parseErr := goparser.ParseFile(fset, path, nil, goparser.ImportsOnly)
			if parseErr != nil {
				return parseErr
			}
			scanned++
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			for _, spec := range file.Imports {
				importPath, unquoteErr := strconv.Unquote(spec.Path.Value)
				if unquoteErr != nil {
					continue
				}
				if isForbiddenCoreModulePath(importPath) {
					violations = append(violations, filepath.ToSlash(rel)+": "+importPath)
				}
			}
			return nil
		})
		if walkErr != nil {
			t.Fatalf("walk module sources: %v", walkErr)
		}
		if scanned < 50 {
			t.Fatalf("scanned %d .go files, want >= 50", scanned)
		}
		if len(violations) > 0 {
			sort.Strings(violations)
			t.Fatalf("forbidden github.com/eshu-hq/eshu/ imports found:\n  %s", strings.Join(violations, "\n  "))
		}
	})

	t.Run("go_mod_has_zero_core_requirements", func(t *testing.T) {
		t.Parallel()

		raw, err := os.ReadFile("go.mod")
		if err != nil {
			t.Fatalf("read go.mod: %v", err)
		}
		for _, line := range strings.Split(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "replace ") || trimmed == "replace (" {
				t.Errorf("go.mod must not contain replace directive: %q", trimmed)
			}
			for _, field := range strings.Fields(line) {
				if isForbiddenCoreModulePath(field) {
					t.Errorf("go.mod references forbidden core module path %q", field)
				}
			}
		}
	})
}

func TestGAEshuPins(t *testing.T) {
	t.Parallel()

	t.Run("seeded_ga_version_classifier", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			mod string
			ver string
		}{
			{mod: "github.com/eshu-hq/eshu-parser", ver: "v0.1.0-rc.1"},
			{mod: "github.com/eshu-hq/eshu-sdk/collector", ver: "v0.4.0-alpha.2"},
			{mod: "github.com/eshu-hq/eshu-sdk/factschema", ver: "v0.2.0-beta.1"},
			{mod: "github.com/eshu-hq/eshu-parser", ver: "v0.0.0-20261226120000-abcdef123456"},
			{mod: "github.com/eshu-hq/eshu-sdk/collector", ver: "v0.4.1-0.20261226120000-abcdef123456"},
			{mod: "github.com/eshu-hq/eshu-sdk/otel", ver: "v0.1.0-rc.1"},
		} {
			if !isForbiddenEshuVersion(tc.mod, tc.ver) {
				t.Errorf("isForbiddenEshuVersion(%q, %q) = false, want true", tc.mod, tc.ver)
			}
		}
		for _, tc := range []struct {
			mod string
			ver string
		}{
			{mod: "github.com/eshu-hq/eshu-parser", ver: "v0.1.0"},
			{mod: "github.com/eshu-hq/eshu-sdk/collector", ver: "v0.5.0"},
			{mod: "github.com/eshu-hq/eshu-sdk/factschema", ver: "v0.2.0"},
			{mod: "github.com/eshu-hq/eshu-sdk/otel", ver: "v0.1.0"},
			{mod: "github.com/eshu-hq/eshu-sdk/parsercontract", ver: "v0.1.0"},
			{mod: "github.com/eshu-hq/eshu-sdk/runtimecontract", ver: "v0.5.0"},
			{mod: "golang.org/x/text", ver: "v0.44.0-0.20260101000000-abcdef123456"},
		} {
			if isForbiddenEshuVersion(tc.mod, tc.ver) {
				t.Errorf("isForbiddenEshuVersion(%q, %q) = true, want false", tc.mod, tc.ver)
			}
		}
	})

	t.Run("go_mod_pins_only_ga_eshu_releases", func(t *testing.T) {
		t.Parallel()

		raw, err := os.ReadFile("go.mod")
		if err != nil {
			t.Fatalf("read go.mod: %v", err)
		}
		reqs := parseGoModRequires(string(raw))
		eshuCount := 0
		for _, req := range reqs {
			if isEshuModulePath(req.Module) {
				eshuCount++
				if isForbiddenEshuVersion(req.Module, req.Version) {
					t.Errorf("go.mod pins non-GA eshu module %s %s (only GA vMAJOR.MINOR.PATCH releases allowed)", req.Module, req.Version)
				}
			}
		}
		if eshuCount < 4 {
			t.Fatalf("checked %d github.com/eshu-hq/eshu-* requires in go.mod, want >= 4", eshuCount)
		}
	})
}

func TestNoDatabaseDriverImports(t *testing.T) {
	t.Parallel()

	t.Run("seeded_db_driver_classifier", func(t *testing.T) {
		t.Parallel()

		for _, forbidden := range []string{
			"github.com/jackc/pgx",
			"github.com/jackc/pgx/v5",
			"github.com/jackc/pgx/v5/pgxpool",
			"github.com/lib/pq",
			"github.com/neo4j/neo4j-go-driver",
			"github.com/neo4j/neo4j-go-driver/v5/neo4j",
			"database/sql/driver",
		} {
			if !isForbiddenDatabaseDriverPath(forbidden) {
				t.Errorf("isForbiddenDatabaseDriverPath(%q) = false, want true", forbidden)
			}
		}
		for _, allowed := range []string{
			"github.com/eshu-hq/eshu-collector-media-import/internal/media",
			"github.com/eshu-hq/eshu-sdk/collector",
			"github.com/eshu-hq/eshu-sdk/otel",
			"go.opentelemetry.io/otel",
			"go.opentelemetry.io/otel/sdk/trace",
			"github.com/go-logr/logr",
			"encoding/json",
		} {
			if isForbiddenDatabaseDriverPath(allowed) {
				t.Errorf("isForbiddenDatabaseDriverPath(%q) = true, want false", allowed)
			}
		}
	})

	t.Run("go_sources_and_mod_have_zero_db_drivers", func(t *testing.T) {
		t.Parallel()

		raw, err := os.ReadFile("go.mod")
		if err != nil {
			t.Fatalf("read go.mod: %v", err)
		}
		for _, req := range parseGoModRequires(string(raw)) {
			if isForbiddenDatabaseDriverPath(req.Module) {
				t.Errorf("go.mod requires forbidden database driver %s %s", req.Module, req.Version)
			}
		}

		root, err := filepath.Abs(".")
		if err != nil {
			t.Fatalf("resolve repo root: %v", err)
		}
		fset := token.NewFileSet()
		var violations []string
		scanned := 0
		walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				switch entry.Name() {
				case ".git", "testdata", "vendor":
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") {
				return nil
			}
			file, parseErr := goparser.ParseFile(fset, path, nil, goparser.ImportsOnly)
			if parseErr != nil {
				return parseErr
			}
			scanned++
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			for _, spec := range file.Imports {
				importPath, unquoteErr := strconv.Unquote(spec.Path.Value)
				if unquoteErr != nil {
					continue
				}
				if isForbiddenDatabaseDriverPath(importPath) {
					violations = append(violations, filepath.ToSlash(rel)+": "+importPath)
				}
			}
			return nil
		})
		if walkErr != nil {
			t.Fatalf("walk module sources: %v", walkErr)
		}
		if scanned < 50 {
			t.Fatalf("scanned %d .go files, want >= 50", scanned)
		}
		if len(violations) > 0 {
			sort.Strings(violations)
			t.Fatalf("forbidden database driver imports found:\n  %s", strings.Join(violations, "\n  "))
		}
	})
}

const maxNonTestGoFilesPerDir = 40

func TestDirectoryCap40NonTestGoFiles(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	counts := make(map[string]int)
	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "testdata", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		relDir, relErr := filepath.Rel(root, filepath.Dir(path))
		if relErr != nil {
			return relErr
		}
		counts[filepath.ToSlash(relDir)]++
		return nil
	})
	if walkErr != nil {
		t.Fatalf("walk module directories: %v", walkErr)
	}
	if len(counts) < 5 {
		t.Fatalf("scanned %d Go package directories, want >= 5", len(counts))
	}

	var violations []string
	for dir, count := range counts {
		if count > maxNonTestGoFilesPerDir {
			violations = append(violations, dir+": "+strconv.Itoa(count)+" non-test .go files (cap "+strconv.Itoa(maxNonTestGoFilesPerDir)+")")
		}
	}
	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("directories exceed %d non-test .go file cap:\n  %s", maxNonTestGoFilesPerDir, strings.Join(violations, "\n  "))
	}
}

const maxGoFileLines = 500

func TestFileCap500Lines(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	var violations []string
	scanned := 0
	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "testdata", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		raw, readErr := os.ReadFile(path) // #nosec G304 -- walks Go source files within repo root.
		if readErr != nil {
			return readErr
		}
		scanned++
		lines := strings.Count(string(raw), "\n")
		if len(raw) > 0 && raw[len(raw)-1] != '\n' {
			lines++
		}
		if lines > maxGoFileLines {
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			violations = append(violations, filepath.ToSlash(rel)+": "+strconv.Itoa(lines)+" lines (cap "+strconv.Itoa(maxGoFileLines)+")")
		}
		return nil
	})
	if walkErr != nil {
		t.Fatalf("walk module sources: %v", walkErr)
	}
	if scanned < 50 {
		t.Fatalf("scanned %d .go files, want >= 50", scanned)
	}
	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(".go files exceed %d-line cap:\n  %s", maxGoFileLines, strings.Join(violations, "\n  "))
	}
}
