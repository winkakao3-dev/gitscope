package report

import (
	"embed"
	"encoding/json"
	"io"
	"strings"
)

//go:embed assets/index.html
var assetsFS embed.FS

const dataToken = "/*__GITSCOPE_DATA__*/{}"

// RenderJSON writes the machine-readable export.
func RenderJSON(a *Analysis, w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(a)
}

// RenderHTML injects the analysis into the self-contained UI and writes it out.
// The result has no external assets: it opens from disk with no network.
func RenderHTML(a *Analysis, w io.Writer) error {
	tmpl, err := assetsFS.ReadFile("assets/index.html")
	if err != nil {
		return err
	}
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	// Neutralise anything that could close the <script> block early.
	payload := strings.NewReplacer(
		"<", "\\u003c",
		">", "\\u003e",
		"&", "\\u0026",
		"\u2028", "\\u2028",
		"\u2029", "\\u2029",
	).Replace(string(data))

	out := strings.Replace(string(tmpl), dataToken, payload, 1)
	_, err = io.WriteString(w, out)
	return err
}
