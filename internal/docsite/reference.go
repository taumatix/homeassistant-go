package docsite

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/doc"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"html/template"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Symbol is one exported declaration of a domain package, as its page shows
// it. ID is its anchor: "Entity", "Entity.TurnOn", "Config.StateTopic".
type Symbol struct {
	ID, Name  string
	Signature string
	Doc       template.HTML
	// Fields are the exported fields of a struct.
	Fields []FieldRow
	// Embeds are the types a struct embeds.
	Embeds []string
	// Values are the constants of an enum.
	Values []ValueRow
	// Funcs construct or return the type, Methods are declared on it.
	Funcs, Methods []Symbol
}

// FieldRow is one struct field.
type FieldRow struct {
	ID, Name, Type, Key string
	Doc                 template.HTML
}

// ValueRow is one constant.
type ValueRow struct{ ID, Name, Value string }

// Section is a titled group of symbols on a page.
type Section struct {
	ID, Title string
	Symbols   []Symbol
}

// reference is what go/doc reads out of one domain package.
type reference struct {
	overview template.HTML
	synopsis string
	sections []Section
}

// reader turns the declarations of one parsed package into symbols.
type reader struct {
	fileset *token.FileSet
	pkg     *doc.Package
}

// readPackage reads the generated package in directory out of code. It is the
// ground truth for every signature and doc comment on a page.
func readPackage(code map[string][]byte, directory, importPath string) (*reference, error) {
	names := []string{}
	for name := range code {
		if path.Dir(name) == directory {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no generated code under %s", directory)
	}
	// The order of the files is the order of the page, so it must not vary.
	slices.Sort(names)
	fileset := token.NewFileSet()
	files := []*ast.File{}
	for _, name := range names {
		file, err := parser.ParseFile(fileset, name, code[name], parser.ParseComments)
		if err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	pkg, err := doc.NewFromFiles(fileset, files, importPath)
	if err != nil {
		return nil, err
	}
	r := reader{fileset: fileset, pkg: pkg}
	return &reference{
		overview: r.html(pkg.Doc),
		synopsis: pkg.Synopsis(pkg.Doc),
		sections: r.sections(),
	}, nil
}

// sections groups the types by what a reader came to do. Anything no group
// names falls in "State and values", so that nothing is left off a page.
func (r reader) sections() []Section {
	control := Section{ID: "control", Title: "Control"}
	state := Section{ID: "state", Title: "State and values"}
	serve := Section{ID: "serve", Title: "Serve over MQTT"}
	config := Section{ID: "config", Title: "MQTT discovery config"}
	for _, t := range r.pkg.Types {
		symbol := r.typeSymbol(t)
		switch t.Name {
		case "Entity", "State":
			control.Symbols = append(control.Symbols, symbol)
		case "Device", "DeviceOption":
			serve.Symbols = append(serve.Symbols, symbol)
		case "Config":
			config.Symbols = append(config.Symbols, symbol)
		case "Attributes":
			state.Symbols = slices.Insert(state.Symbols, 0, symbol)
		default:
			state.Symbols = append(state.Symbols, symbol)
		}
	}
	// Functions which return a type of another package: state readers and
	// service options.
	for _, f := range r.pkg.Funcs {
		control.Symbols = append(control.Symbols, r.funcSymbol(f.Name, f))
	}
	sections := []Section{}
	for _, section := range []Section{control, serve, state, config} {
		if len(section.Symbols) > 0 {
			sections = append(sections, section)
		}
	}
	return sections
}

func (r reader) typeSymbol(t *doc.Type) Symbol {
	symbol := Symbol{ID: t.Name, Name: t.Name, Doc: r.html(t.Doc)}
	spec := t.Decl.Specs[0].(*ast.TypeSpec)
	if structure, ok := spec.Type.(*ast.StructType); ok {
		symbol.Signature = "type " + t.Name + " struct"
		for _, field := range structure.Fields.List {
			typeName := types.ExprString(field.Type)
			if len(field.Names) == 0 {
				symbol.Embeds = append(symbol.Embeds, typeName)
				continue
			}
			for _, name := range field.Names {
				symbol.Fields = append(symbol.Fields, FieldRow{
					ID: t.Name + "." + name.Name, Name: name.Name, Type: typeName,
					Key: jsonKey(field.Tag), Doc: r.html(fieldDescription(name.Name, field.Doc.Text())),
				})
			}
		}
	} else {
		assign := " "
		if spec.Assign.IsValid() {
			assign = " = "
		}
		symbol.Signature = "type " + t.Name + assign + types.ExprString(spec.Type)
	}
	for _, values := range t.Consts {
		symbol.Values = append(symbol.Values, constants(values)...)
	}
	for _, f := range t.Funcs {
		symbol.Funcs = append(symbol.Funcs, r.funcSymbol(f.Name, f))
	}
	for _, m := range t.Methods {
		symbol.Methods = append(symbol.Methods, r.funcSymbol(t.Name+"."+m.Name, m))
	}
	return symbol
}

func (r reader) funcSymbol(id string, f *doc.Func) Symbol {
	declaration := *f.Decl
	declaration.Body, declaration.Doc = nil, nil
	var signature bytes.Buffer
	if err := format.Node(&signature, r.fileset, &declaration); err != nil {
		signature.WriteString(f.Name)
	}
	return Symbol{ID: id, Name: f.Name, Signature: signature.String(), Doc: r.html(f.Doc)}
}

func constants(values *doc.Value) []ValueRow {
	rows := []ValueRow{}
	for _, s := range values.Decl.Specs {
		spec := s.(*ast.ValueSpec)
		for i, name := range spec.Names {
			if !name.IsExported() {
				continue
			}
			row := ValueRow{ID: name.Name, Name: name.Name}
			if i < len(spec.Values) {
				row.Value = types.ExprString(spec.Values[i])
			}
			rows = append(rows, row)
		}
	}
	return rows
}

var backticked = regexp.MustCompile("`([^`<>]+)`")

// html renders a Go doc comment, with the backticks of core's descriptions as
// code.
func (r reader) html(comment string) template.HTML {
	if strings.TrimSpace(comment) == "" {
		return ""
	}
	rendered := string(r.pkg.Printer().HTML(r.pkg.Parser().Parse(comment)))
	return template.HTML(backticked.ReplaceAllString(rendered, "<code>$1</code>"))
}

var (
	declares = regexp.MustCompile(`^is the "[^"]*" (?:option|attribute|key)`)
	// The label may hold parentheses of its own and wrap over lines.
	labelOnly = regexp.MustCompile(`^\(((?:[^()]|\([^()]*\))*)\)\.`)
)

// fieldDescription drops the opening of a field comment which only repeats the
// name and key the table already shows.
func fieldDescription(name, comment string) string {
	rest, found := strings.CutPrefix(strings.ReplaceAll(comment, "\n", " "), name+" ")
	if !found || !declares.MatchString(rest) {
		return comment
	}
	// Re-cut from the original so that its paragraphs survive.
	_, after, _ := strings.Cut(comment, `"`)
	_, after, _ = strings.Cut(after, `"`)
	after = strings.TrimSpace(after)
	for _, noun := range []string{"option", "attribute", "key"} {
		if trimmed, ok := strings.CutPrefix(after, noun); ok {
			after = strings.TrimSpace(trimmed)
			break
		}
	}
	after = labelOnly.ReplaceAllString(after, "$1.")
	return strings.TrimSpace(strings.TrimPrefix(after, "."))
}

func jsonKey(tag *ast.BasicLit) string {
	if tag == nil {
		return ""
	}
	unquoted, err := strconv.Unquote(tag.Value)
	if err != nil {
		return ""
	}
	key, _, _ := strings.Cut(reflect.StructTag(unquoted).Get("json"), ",")
	return key
}
