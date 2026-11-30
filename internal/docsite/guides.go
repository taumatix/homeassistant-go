package docsite

import (
	"bytes"
	"fmt"
	"html"
	"html/template"
	"os"
	"path/filepath"
	"strings"
)

// examplesFile holds the compiled code the guides quote.
const examplesFile = source + "/examples/examples.go"

// guideBody renders content/<slug>.html. Its {{snippet "name"}} and
// {{file "path"}} actions quote code which the module compiles and tests.
func guideBody(root, slug string, site Site) (template.HTML, error) {
	snippets, err := Snippets(filepath.Join(root, examplesFile))
	if err != nil {
		return "", err
	}
	fragment := filepath.Join(root, source, "content", slug+".html")
	parsed, err := template.New(slug + ".html").Funcs(template.FuncMap{
		"snippet": func(name string) (template.HTML, error) {
			code, ok := snippets[name]
			if !ok {
				return "", fmt.Errorf("no snippet %q in %s", name, examplesFile)
			}
			return codeBlock(code), nil
		},
		"file": func(name string) (template.HTML, error) {
			content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
			if err != nil {
				return "", err
			}
			return codeBlock(string(content)), nil
		},
	}).ParseFiles(fragment)
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	if err := parsed.Execute(&out, site); err != nil {
		return "", err
	}
	return template.HTML(out.String()), nil
}

func codeBlock(code string) template.HTML {
	return template.HTML("<pre><code>" + html.EscapeString(strings.TrimRight(code, "\n")) + "</code></pre>")
}

// Snippets reads the regions of a Go file between "// docs:begin <name>" and
// "// docs:end", with their common indentation removed.
func Snippets(file string) (map[string]string, error) {
	content, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	snippets := map[string]string{}
	name, lines := "", []string{}
	for number, line := range strings.Split(string(content), "\n") {
		marker := strings.TrimSpace(line)
		switch begin, isBegin := strings.CutPrefix(marker, "// docs:begin "); {
		case isBegin && name != "":
			return nil, fmt.Errorf("%s:%d: %q begins inside %q", file, number+1, begin, name)
		case isBegin && snippets[begin] != "":
			return nil, fmt.Errorf("%s:%d: two snippets are named %q", file, number+1, begin)
		case isBegin:
			name, lines = begin, nil
		case marker == "// docs:end" && name == "":
			return nil, fmt.Errorf("%s:%d: docs:end without a beginning", file, number+1)
		case marker == "// docs:end":
			snippets[name], name = dedent(lines), ""
		case name != "":
			lines = append(lines, line)
		}
	}
	if name != "" {
		return nil, fmt.Errorf("%s: the snippet %q never ends", file, name)
	}
	return snippets, nil
}

func dedent(lines []string) string {
	indent := -1
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if tabs := len(line) - len(strings.TrimLeft(line, "\t")); indent < 0 || tabs < indent {
			indent = tabs
		}
	}
	out := make([]string, len(lines))
	for i, line := range lines {
		if len(line) >= indent && indent > 0 {
			line = line[indent:]
		}
		out[i] = line
	}
	return strings.Join(out, "\n")
}
