package languages

import (
	"path/filepath"
	"strings"
)

// Language describes everything GitScope needs to know to analyse a file:
// how it looks, how it comments, and how it branches.
type Language struct {
	Name        string
	Color       string
	Extensions  []string
	Filenames   []string
	LineComment []string
	BlockStart  string
	BlockEnd    string
	BranchWords []string
	Braced      bool // blocks delimited by { }
	Indented    bool // blocks delimited by indentation
	Prose       bool // not executable code (docs, data, config)
}

const UnknownName = "Other"

var catalog = []Language{
	{
		Name: "Go", Color: "#00ADD8", Extensions: []string{".go"},
		LineComment: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		BranchWords: []string{"if", "for", "switch", "case", "select", "&&", "||"}, Braced: true,
	},
	{
		Name: "Rust", Color: "#DEA584", Extensions: []string{".rs"},
		LineComment: []string{"//", "///"}, BlockStart: "/*", BlockEnd: "*/",
		BranchWords: []string{"if", "loop", "while", "for", "match", "=>", "&&", "||", "?"}, Braced: true,
	},
	{
		Name: "TypeScript", Color: "#3178C6", Extensions: []string{".ts", ".tsx", ".mts", ".cts"},
		LineComment: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		// No "?" — optional chaining and type annotations would drown the signal.
		BranchWords: []string{"if", "for", "while", "switch", "case", "catch", "&&", "||"}, Braced: true,
	},
	{
		Name: "JavaScript", Color: "#F1E05A", Extensions: []string{".js", ".jsx", ".mjs", ".cjs"},
		LineComment: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		BranchWords: []string{"if", "for", "while", "switch", "case", "catch", "&&", "||"}, Braced: true,
	},
	{
		Name: "Python", Color: "#3572A5", Extensions: []string{".py", ".pyw", ".pyi"},
		LineComment: []string{"#"}, BlockStart: `"""`, BlockEnd: `"""`,
		BranchWords: []string{"if", "elif", "for", "while", "except", "and", "or"}, Indented: true,
	},
	{
		Name: "Java", Color: "#B07219", Extensions: []string{".java"},
		LineComment: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		BranchWords: []string{"if", "for", "while", "switch", "case", "catch", "&&", "||", "?"}, Braced: true,
	},
	{
		Name: "Kotlin", Color: "#A97BFF", Extensions: []string{".kt", ".kts"},
		LineComment: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		BranchWords: []string{"if", "for", "while", "when", "->", "catch", "&&", "||", "?"}, Braced: true,
	},
	{
		Name: "Swift", Color: "#F05138", Extensions: []string{".swift"},
		LineComment: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		BranchWords: []string{"if", "for", "while", "switch", "case", "guard", "catch", "&&", "||", "?"}, Braced: true,
	},
	{
		Name: "C", Color: "#8A8A8A", Extensions: []string{".c", ".h"},
		LineComment: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		BranchWords: []string{"if", "for", "while", "switch", "case", "&&", "||", "?"}, Braced: true,
	},
	{
		Name: "C++", Color: "#F34B7D", Extensions: []string{".cpp", ".cc", ".cxx", ".hpp", ".hh", ".hxx"},
		LineComment: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		BranchWords: []string{"if", "for", "while", "switch", "case", "catch", "&&", "||", "?"}, Braced: true,
	},
	{
		Name: "C#", Color: "#178600", Extensions: []string{".cs"},
		LineComment: []string{"//", "///"}, BlockStart: "/*", BlockEnd: "*/",
		BranchWords: []string{"if", "for", "foreach", "while", "switch", "case", "catch", "&&", "||", "?"}, Braced: true,
	},
	{
		Name: "Ruby", Color: "#CC342D", Extensions: []string{".rb", ".rake"},
		LineComment: []string{"#"}, BlockStart: "=begin", BlockEnd: "=end",
		BranchWords: []string{"if", "unless", "while", "until", "for", "case", "when", "rescue", "and", "or"}, Indented: true,
	},
	{
		Name: "PHP", Color: "#777BB4", Extensions: []string{".php", ".phtml"},
		LineComment: []string{"//", "#"}, BlockStart: "/*", BlockEnd: "*/",
		BranchWords: []string{"if", "foreach", "for", "while", "switch", "case", "catch", "&&", "||", "?"}, Braced: true,
	},
	{
		Name: "Shell", Color: "#89E051", Extensions: []string{".sh", ".bash", ".zsh", ".fish"},
		LineComment: []string{"#"}, BranchWords: []string{"if", "then", "for", "while", "case", "elif", "&&", "||"},
	},
	{
		Name: "Dart", Color: "#00B4AB", Extensions: []string{".dart"},
		LineComment: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		BranchWords: []string{"if", "for", "while", "switch", "case", "catch", "&&", "||", "?"}, Braced: true,
	},
	{
		Name: "Scala", Color: "#C22D40", Extensions: []string{".scala", ".sc"},
		LineComment: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
		BranchWords: []string{"if", "for", "while", "match", "case", "catch", "&&", "||"}, Braced: true,
	},
	{
		Name: "Elixir", Color: "#9B7FB9", Extensions: []string{".ex", ".exs"},
		LineComment: []string{"#"}, BranchWords: []string{"if", "cond", "case", "cond", "rescue", "and", "or"},
	},
	{
		Name: "Zig", Color: "#EC915C", Extensions: []string{".zig"},
		LineComment: []string{"//"}, BranchWords: []string{"if", "for", "while", "switch", "catch", "and", "or", "else"}, Braced: true,
	},
	{
		Name: "Lua", Color: "#5C7CFA", Extensions: []string{".lua"},
		LineComment: []string{"--"}, BlockStart: "--[[", BlockEnd: "]]",
		BranchWords: []string{"if", "for", "while", "elseif", "and", "or"}, Indented: true,
	},
	{
		Name: "Vue", Color: "#41B883", Extensions: []string{".vue"},
		LineComment: []string{"//"}, BlockStart: "<!--", BlockEnd: "-->",
		BranchWords: []string{"if", "for", "while", "catch", "&&", "||"}, Braced: true,
	},
	{
		Name: "Svelte", Color: "#FF5722", Extensions: []string{".svelte"},
		LineComment: []string{"//"}, BlockStart: "<!--", BlockEnd: "-->",
		BranchWords: []string{"if", "each", "await", "catch", "&&", "||"}, Braced: true,
	},
	{
		Name: "HTML", Color: "#E34C26", Extensions: []string{".html", ".htm", ".xhtml"},
		BlockStart: "<!--", BlockEnd: "-->", Prose: true,
	},
	{
		Name: "CSS", Color: "#663399", Extensions: []string{".css"},
		BlockStart: "/*", BlockEnd: "*/", Prose: true,
	},
	{
		Name: "SCSS", Color: "#CF649A", Extensions: []string{".scss", ".sass", ".less"},
		LineComment: []string{"//"}, BlockStart: "/*", BlockEnd: "*/", Prose: true,
	},
	{
		Name: "SQL", Color: "#E38C00", Extensions: []string{".sql"},
		LineComment: []string{"--"}, BlockStart: "/*", BlockEnd: "*/",
		BranchWords: []string{"case", "when", "if", "and", "or"},
	},
	{
		Name: "Protocol Buffers", Color: "#9C27B0", Extensions: []string{".proto"},
		LineComment: []string{"//"}, BlockStart: "/*", BlockEnd: "*/",
	},
	{
		Name: "reStructuredText", Color: "#7FA6C7", Extensions: []string{".rst"}, Prose: true,
	},
	{
		Name: "Markdown", Color: "#58A6FF", Extensions: []string{".md", ".markdown", ".mdx"}, Prose: true,
	},
	{
		Name: "Text", Color: "#8CA1B3", Extensions: []string{".txt", ".text", ".log", ".rst.txt"}, Prose: true,
	},
	{
		Name: "YAML", Color: "#CB171E", Extensions: []string{".yml", ".yaml"}, LineComment: []string{"#"}, Prose: true,
	},
	{
		Name: "JSON", Color: "#8BC9FF", Extensions: []string{".json", ".jsonc", ".json5"}, Prose: true,
	},
	{
		Name: "TOML", Color: "#9C4221", Extensions: []string{".toml"}, LineComment: []string{"#"}, Prose: true,
	},
	{
		Name: "XML", Color: "#4D9DE0", Extensions: []string{".xml", ".plist", ".xsd"}, BlockStart: "<!--", BlockEnd: "-->", Prose: true,
	},
	{
		Name: "Makefile", Color: "#427819", Filenames: []string{"Makefile", "makefile", "GNUmakefile", "Makefile.am"},
		LineComment: []string{"#"},
	},
	{
		Name: "Dockerfile", Color: "#384D54", Filenames: []string{"Dockerfile", "Containerfile"},
		Extensions: []string{".dockerfile"}, LineComment: []string{"#"},
	},
	{
		Name: "Terraform", Color: "#7B42BC", Extensions: []string{".tf", ".tfvars"},
		LineComment: []string{"#"}, BlockStart: "/*", BlockEnd: "*/",
	},
	{
		Name: UnknownName, Color: "#7D8590",
	},
}

var (
	byExt  = map[string]*Language{}
	byFile = map[string]*Language{}
	byName = map[string]*Language{}
)

func init() {
	for i := range catalog {
		l := &catalog[i]
		byName[l.Name] = l
		for _, e := range l.Extensions {
			byExt[strings.ToLower(e)] = l
		}
		for _, f := range l.Filenames {
			byFile[strings.ToLower(f)] = l
		}
	}
}

// ForPath resolves the language of a tracked file.
func ForPath(path string) Language {
	base := strings.ToLower(filepath.Base(path))
	if l, ok := byFile[base]; ok {
		return *l
	}
	// Special case: Dockerfile.something
	if strings.HasPrefix(base, "dockerfile") {
		return *byName["Dockerfile"]
	}
	ext := strings.ToLower(filepath.Ext(path))
	if l, ok := byExt[ext]; ok {
		return *l
	}
	return *byName[UnknownName]
}

// Get returns a language by name, or Other.
func Get(name string) Language {
	if l, ok := byName[name]; ok {
		return *l
	}
	return *byName[UnknownName]
}

// All returns every known language (for the visual map legend).
func All() []Language {
	out := make([]Language, 0, len(catalog))
	for i := range catalog {
		out = append(out, catalog[i])
	}
	return out
}
