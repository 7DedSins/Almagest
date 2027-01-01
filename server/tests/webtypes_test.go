package tests

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// webTypesFile is made from the API reference by the test below, so the web app and the server cannot disagree about a field.
const webTypesFile = "../../web/src/lib/api/types.ts"

// TestWebTypes is red when the reference has changed and the TypeScript file has not. This writes it again, in the folder server:
//
//	ALMAGEST_WRITE=1 go test ./tests -run TestWebTypes
func TestWebTypes(t *testing.T) {
	ref := loadReference()
	storeOK(t, ref.err)
	want := webTypes(t, ref.doc)

	if os.Getenv("ALMAGEST_WRITE") != "" {
		storeOK(t, os.WriteFile(webTypesFile, []byte(want), 0o644))
	}

	got, err := os.ReadFile(webTypesFile)
	storeOK(t, err)

	if string(got) != want {
		t.Errorf("%s does not fit the API reference. Write it again: ALMAGEST_WRITE=1 go test ./tests -run TestWebTypes", webTypesFile)
	}
}

// webTypes gives the whole TypeScript file: one type for each schema, then one line for each address that answers with JSON or with nothing.
func webTypes(t *testing.T, doc *openapi3.T) string {
	var types, addresses, operations strings.Builder

	for _, name := range slices.Sorted(maps.Keys(doc.Components.Schemas)) {
		fmt.Fprintf(&types, "export type %s = %s;\n\n", name, tsType(t, &openapi3.SchemaRef{Value: doc.Components.Schemas[name].Value}, ""))
	}

	paths := doc.Paths.Map()

	for _, path := range slices.Sorted(maps.Keys(paths)) {
		methods := paths[path].Operations()

		for _, method := range slices.Sorted(maps.Keys(methods)) {
			operation := methods[method]
			answer, ok := tsAnswer(t, operation)

			// Covers, events, health checks and the reference itself are not JSON. The page asks for them in another way.
			if !ok {
				continue
			}

			// For example: getBook: 'GET /api/v1/books/{id}',
			fmt.Fprintf(&addresses, "\t%s: '%s %s',\n", operation.OperationID, method, path)
			fmt.Fprintf(&operations, "\t%s: {%s answer: %s };\n", operation.OperationID, tsRequest(t, operation), answer)
		}
	}

	return "// Made from server/internal/api/openapi.yaml by TestWebTypes in server/tests. Do not change it by hand.\n\n" + types.String() +
		"// The method and the path of each address.\nexport const addresses = {\n" + addresses.String() + "} as const;\n\n" +
		"// What each address wants and answers.\nexport type Operations = {\n" + operations.String() + "};\n"
}

// tsAnswer gives the type of the good answer. ok is false when that answer is not JSON.
func tsAnswer(t *testing.T, operation *openapi3.Operation) (text string, ok bool) {
	for _, status := range slices.Sorted(maps.Keys(operation.Responses.Map())) {
		if status[0] != '2' {
			continue
		}

		content := operation.Responses.Value(status).Value.Content

		// 204 and the 202 of stopScan have no body.
		if len(content) == 0 {
			return "undefined", true
		}

		media := content["application/json"]

		if media == nil {
			return "", false
		}

		return tsType(t, media.Schema, "\t"), true
	}

	t.Errorf("%s has no good answer", operation.OperationID)
	return "", false
}

// tsRequest gives the parts of a request, for example " path: { id: string };".
func tsRequest(t *testing.T, operation *openapi3.Operation) string {
	var text strings.Builder

	for _, place := range []string{openapi3.ParameterInPath, openapi3.ParameterInQuery} {
		var fields []string
		optional := "?"

		for _, parameter := range operation.Parameters {
			if parameter.Value.In != place {
				continue
			}

			mark := "?"

			if parameter.Value.Required {
				mark, optional = "", ""
			}

			fields = append(fields, parameter.Value.Name+mark+": "+tsType(t, parameter.Value.Schema, ""))
		}

		if fields != nil {
			fmt.Fprintf(&text, " %s%s: { %s };", place, optional, strings.Join(fields, "; "))
		}
	}

	if operation.RequestBody != nil {
		fmt.Fprintf(&text, " body: %s;", tsType(t, operation.RequestBody.Value.Content["application/json"].Schema, "\t"))
	}

	return text.String()
}

// tsType turns a schema into a TypeScript type. indent is the white space in front of the line on which the type begins.
func tsType(t *testing.T, ref *openapi3.SchemaRef, indent string) string {
	// "#/components/schemas/Book" gives "Book".
	if ref.Ref != "" {
		return ref.Ref[strings.LastIndex(ref.Ref, "/")+1:]
	}

	schema := ref.Value
	text := ""

	switch {
	case len(schema.AllOf) == 1:
		text = tsType(t, schema.AllOf[0], indent)
	case len(schema.Enum) != 0:
		var words []string

		for _, value := range schema.Enum {
			// The word null stands in some lists. Nullable below adds it.
			switch value := value.(type) {
			case string:
				words = append(words, "'"+value+"'")
			case nil:
			default:
				// A number, such as the 30 days of a key.
				words = append(words, fmt.Sprint(value))
			}
		}

		text = strings.Join(words, " | ")
	case schema.Type.Is("array"):
		text = "Array<" + tsType(t, schema.Items, indent) + ">"
	case schema.Type.Is("object") && len(schema.Properties) != 0:
		text = tsObject(t, schema, indent)
	// An object with any fields, such as a Locator.
	case schema.Type.Is("object") && schema.AdditionalProperties.Has != nil && *schema.AdditionalProperties.Has:
		text = "Record<string, unknown>"
	case schema.Type.Is("object") && schema.AdditionalProperties.Schema != nil:
		text = "Record<string, " + tsType(t, schema.AdditionalProperties.Schema, indent) + ">"
	case schema.Type.Is("string"), schema.Type.Is("boolean"):
		text = schema.Type.Slice()[0]
	case schema.Type.Is("integer"), schema.Type.Is("number"):
		text = "number"
	default:
		data, _ := json.Marshal(schema)
		t.Errorf("the generator does not know this kind of schema: %s", data)
	}

	if schema.Nullable {
		text += " | null"
	}

	return text
}

func tsObject(t *testing.T, schema *openapi3.Schema, indent string) string {
	var text strings.Builder
	text.WriteString("{\n")

	for _, name := range slices.Sorted(maps.Keys(schema.Properties)) {
		mark := "?"

		if slices.Contains(schema.Required, name) {
			mark = ""
		}

		fmt.Fprintf(&text, "%s\t%s%s: %s;\n", indent, name, mark, tsType(t, schema.Properties[name], indent+"\t"))
	}

	return text.String() + indent + "}"
}

// TestWebTypesKnowsEveryAddress: an address that the generator leaves out must be one of these.
func TestWebTypesKnowsEveryAddress(t *testing.T) {
	ref := loadReference()
	storeOK(t, ref.err)
	text := webTypes(t, ref.doc)
	var missing []string

	for path, item := range ref.doc.Paths.Map() {
		for method := range item.Operations() {
			// The OPDS catalog answers with XML for e-reader apps. The page does not call it.
			if !strings.HasPrefix(path, "/opds/") && !strings.Contains(text, "'"+method+" "+path+"'") {
				missing = append(missing, method+" "+path)
			}
		}
	}

	slices.Sort(missing)
	want := []string{
		http.MethodGet + " /api/v1/covers/{key}/{file}", http.MethodGet + " /api/v1/events", http.MethodGet + " /api/v1/files/{id}/download", http.MethodGet + " /api/v1/files/{id}/parts/{version}/{number}",
		http.MethodGet + " /api/v1/openapi.yaml",
		http.MethodGet + " /healthz", http.MethodGet + " /readyz",
	}

	if !slices.Equal(missing, want) {
		t.Errorf("left out = %q, want %q", missing, want)
	}
}

const webReferenceFile = "../../web/src/lib/api/reference.ts"

func TestWebTypesReference(t *testing.T) {
	ref := loadReference()
	storeOK(t, ref.err)
	var out strings.Builder
	header, _, _ := strings.Cut(webTypes(t, ref.doc), "\n\n")
	fmt.Fprintf(&out, "%s\n\nexport const reference = [\n", header)
	paths := ref.doc.Paths.Map()

	for _, path := range slices.Sorted(maps.Keys(paths)) {
		methods := paths[path].Operations()

		for _, method := range slices.Sorted(maps.Keys(methods)) {
			operation := methods[method]
			group := operation.Tags[0]

			switch group {
			case "Manage":
				group = "Scans and libraries"
			case "OPDS":
				group = "E-reader apps"
			}

			row := struct {
				Method  string `json:"method"`
				Path    string `json:"path"`
				Summary string `json:"summary"`
				Group   string `json:"group"`
				Access  any    `json:"access"`
				Body    string `json:"body,omitempty"`
			}{Method: method, Path: path, Summary: operation.Summary, Group: group, Access: operation.Extensions["x-almagest-access"]}

			if operation.RequestBody != nil && slices.Contains([]string{"POST", "PUT", "PATCH"}, method) {
				if example := operation.RequestBody.Value.Content["application/json"].Example; example != nil {
					body, err := json.Marshal(example)
					storeOK(t, err)
					row.Body = string(body)
				}
			}

			line, err := json.Marshal(row)
			storeOK(t, err)
			fmt.Fprintf(&out, "\t%s,\n", line)
		}
	}

	out.WriteString("] as const;\n")

	if os.Getenv("ALMAGEST_WRITE") != "" {
		storeOK(t, os.WriteFile(webReferenceFile, []byte(out.String()), 0o644))
	}

	got, err := os.ReadFile(webReferenceFile)
	storeOK(t, err)

	if string(got) != out.String() {
		t.Errorf("%s does not fit the API reference. Write it again: ALMAGEST_WRITE=1 go test ./tests -run TestWebTypesReference", webReferenceFile)
	}
}
