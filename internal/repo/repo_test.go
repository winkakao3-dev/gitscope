package repo

import "testing"

func TestShouldSkipPath(t *testing.T) {
	skipped := []string{
		"node_modules/lodash/index.js",
		"vendor/github.com/pkg/errors/errors.go",
		"dist/bundle.js",
		".git/config",
		"__pycache__/mod.cpython-311.pyc",
		"build/output.bin",
	}
	for _, p := range skipped {
		if !shouldSkipPath(p) {
			t.Errorf("shouldSkipPath(%q) = false, want true", p)
		}
	}
	kept := []string{"main.go", "internal/repo/repo.go", "src/index.js", "docs/guide.md"}
	for _, p := range kept {
		if shouldSkipPath(p) {
			t.Errorf("shouldSkipPath(%q) = true, want false", p)
		}
	}
}

func TestIsGenerated(t *testing.T) {
	generated := []string{
		"app.min.js", "api.pb.go", "types_pb2.py", "main.bundle.js",
		"go.sum", "package-lock.json", "yarn.lock", "src/generated/client.ts",
		"migrations/0001_initial.py",
	}
	for _, p := range generated {
		if !isGenerated(p) {
			t.Errorf("isGenerated(%q) = false, want true", p)
		}
	}
	if isGenerated("internal/repo/repo.go") {
		t.Error("hand-written source must not be flagged as generated")
	}
}

func TestIsTest(t *testing.T) {
	tests := []string{
		"internal/repo/repo_test.go", "src/app.test.js", "src/app.spec.ts",
		"tests/test_models.py", "tests/models.py", "__tests__/sum.js",
		"spec/models_spec.rb", "src/UserTest.java",
	}
	for _, p := range tests {
		if !isTest(p) {
			t.Errorf("isTest(%q) = false, want true", p)
		}
	}
	prod := []string{"internal/repo/repo.go", "src/app.js", "src/models.py"}
	for _, p := range prod {
		if isTest(p) {
			t.Errorf("isTest(%q) = true, want false", p)
		}
	}
}

func TestIsDocAndConfig(t *testing.T) {
	if !isDoc("README.md") || !isDoc("docs/design.md") || !isDoc("LICENSE") || !isDoc("CHANGES.rst") {
		t.Error("documentation files not detected")
	}
	if isDoc("main.go") {
		t.Error("source file mistaken for documentation")
	}
	if !isConfig("Dockerfile") || !isConfig("config/app.yaml") || !isConfig(".github/workflows/ci.yml") {
		t.Error("config files not detected")
	}
}

func TestLooksBinaryByExt(t *testing.T) {
	if !looksBinaryByExt("logo.PNG") || !looksBinaryByExt("archive.tar.gz") || !looksBinaryByExt("font.woff2") {
		t.Error("binary extensions not detected")
	}
	if looksBinaryByExt("main.go") {
		t.Error("source extension must not be binary")
	}
}

func TestIsBinaryContent(t *testing.T) {
	if !isBinaryContent([]byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0x01, 0x02}) {
		t.Error("content with NUL bytes should be binary")
	}
	text := []byte("package main\n\nfunc main() {}\n")
	if isBinaryContent(text) {
		t.Error("plain source should not be binary")
	}
	if isBinaryContent(nil) {
		t.Error("empty content should not be binary")
	}
}

func TestSourceFiltersOutNoise(t *testing.T) {
	r := &Repository{Files: []FileEntry{
		{Path: "main.go"},
		{Path: "main.min.js", IsGenerated: true},
		{Path: "logo.png", IsBinary: true, Skipped: true},
		{Path: "big.bin", Skipped: true},
	}}
	src := r.Source()
	if len(src) != 1 || src[0].Path != "main.go" {
		t.Errorf("Source() = %+v, want only main.go", src)
	}
}
