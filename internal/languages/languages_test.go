package languages

import "testing"

func TestForPathByExtension(t *testing.T) {
	cases := map[string]string{
		"internal/repo/repo.go":  "Go",
		"src/main.rs":            "Rust",
		"app/components/App.tsx": "TypeScript",
		"legacy.js":              "JavaScript",
		"main.py":                "Python",
		"docs/guide.rst":         "reStructuredText",
		"README.md":              "Markdown",
		"config.yaml":            "YAML",
		"Makefile":               "Makefile",
		"Dockerfile":             "Dockerfile",
		"Dockerfile.prod":        "Dockerfile",
		"mystery.weird":          "Other",
	}
	for path, want := range cases {
		if got := ForPath(path).Name; got != want {
			t.Errorf("ForPath(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestForPathIsCaseInsensitive(t *testing.T) {
	if got := ForPath("MAIN.GO").Name; got != "Go" {
		t.Errorf("ForPath(MAIN.GO) = %q, want Go", got)
	}
}

func TestGetFallsBackToOther(t *testing.T) {
	if got := Get("Klingon").Name; got != UnknownName {
		t.Errorf("Get(Klingon) = %q, want %q", got, UnknownName)
	}
	if got := Get("Go").Color; got != "#00ADD8" {
		t.Errorf("Go colour = %q", got)
	}
}

func TestEveryLanguageHasAColour(t *testing.T) {
	for _, l := range All() {
		if len(l.Color) != 7 || l.Color[0] != '#' {
			t.Errorf("language %q has invalid colour %q", l.Name, l.Color)
		}
	}
}

func TestProseLanguagesCarryNoBranchWords(t *testing.T) {
	for _, l := range All() {
		if l.Prose && len(l.BranchWords) > 0 {
			t.Errorf("%q is prose but declares branch words", l.Name)
		}
	}
}
