package tests

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	"github.com/7DedSins/Almagest/server/internal/api"
)

const referenceFile = "../internal/api/openapi.yaml"

// reference is the API reference, ready to compare with real answers.
type reference struct {
	doc    *openapi3.T
	router routers.Router
	err    error
}

// loadReference reads the file once for all tests.
var loadReference = sync.OnceValue(func() (r reference) {
	r.doc, r.err = openapi3.NewLoader().LoadFromFile(referenceFile)

	if r.err != nil {
		return r
	}

	if r.err = r.doc.Validate(context.Background()); r.err != nil {
		return r
	}

	// A field that the reference does not know is a mistake here. In the file itself this is not said, because an app must accept new fields.
	seen := map[*openapi3.Schema]bool{}

	for _, schema := range r.doc.Components.Schemas {
		closeObjects(schema, seen)
	}

	for _, path := range r.doc.Paths.Map() {
		for _, operation := range path.Operations() {
			for _, response := range operation.Responses.Map() {
				for _, media := range response.Value.Content {
					closeObjects(media.Schema, seen)
				}
			}
		}
	}

	r.router, r.err = gorillamux.NewRouter(r.doc)
	return r
})

func closeObjects(ref *openapi3.SchemaRef, seen map[*openapi3.Schema]bool) {
	if ref == nil || ref.Value == nil || seen[ref.Value] {
		return
	}

	schema := ref.Value
	seen[schema] = true

	if len(schema.Properties) != 0 {
		no := false
		schema.AdditionalProperties.Has = &no
	}

	for _, property := range schema.Properties {
		closeObjects(property, seen)
	}

	for _, part := range schema.AllOf {
		closeObjects(part, seen)
	}

	closeObjects(schema.Items, seen)
}

// checkReference compares a real answer with the reference. After a good answer, the request must be right too, so no parameter is forgotten there.
func checkReference(t *testing.T, r *http.Request, body string, w *httptest.ResponseRecorder) {
	t.Helper()
	ref := loadReference()

	if ref.err != nil {
		t.Fatal(ref.err)
	}

	route, params, err := ref.router.FindRoute(r)

	if err != nil {
		// Not in the reference: then the server must not know this address either. The pages of the web app are not a part of it, and HEAD is GET without the body.
		if w.Code < 300 && strings.HasPrefix(r.URL.Path, "/api") && !strings.HasPrefix(r.URL.Path, "/apiary") && r.Method != http.MethodHead {
			t.Errorf("%s %s = %d, but the reference does not have it: %v", r.Method, r.URL.Path, w.Code, err)
		}

		return
	}

	r = r.Clone(context.Background())
	r.Body = io.NopCloser(strings.NewReader(body))
	request := &openapi3filter.RequestValidationInput{Request: r, PathParams: params, Route: route, Options: &openapi3filter.Options{
		AuthenticationFunc: openapi3filter.NoopAuthenticationFunc, IncludeResponseStatus: true, MultiError: true,
	}}

	if w.Code < 300 {
		if err := openapi3filter.ValidateRequest(r.Context(), request); err != nil {
			t.Errorf("%s %s works, but the reference does not allow the request: %v", r.Method, r.URL.Path, err)
		}
	}

	// A downloaded book has any media type, and the checker only knows how to read a few.
	if w.Header().Get("Content-Disposition") != "" || strings.HasPrefix(w.Header().Get("Content-Type"), "application/atom+xml") {
		request.Options.ExcludeResponseBody = true
	}

	answer := &openapi3filter.ResponseValidationInput{RequestValidationInput: request, Status: w.Code, Header: w.Header(), Options: request.Options}
	answer.Body = io.NopCloser(bytes.NewReader(w.Body.Bytes()))

	if err := openapi3filter.ValidateResponse(r.Context(), answer); err != nil {
		t.Errorf("%s %s = %d is not as the reference says: %v\n%s", r.Method, r.URL.Path, w.Code, err, w.Body)
	}

	// "default" would allow everything. Each number must be there by itself.
	if route.Operation.Responses.Status(w.Code) == nil {
		t.Errorf("%s %s = %d, but the reference does not have this number", r.Method, r.URL.Path, w.Code)
	}
}

// TestReferenceHasAllAddresses: the table of the server and the reference have the same lines with the same access.
func TestReferenceHasAllAddresses(t *testing.T) {
	ref := loadReference()
	storeOK(t, ref.err)
	names := map[api.Access]string{api.Public: "Public", api.SignedIn: "SignedIn", api.Owner: "Owner", api.Scan: "Scan", api.Look: "Look", api.Read: "Read", api.AppPassword: "AppPassword"}
	var want, got []string

	for _, route := range newAPITest(t).server.Routes() {
		want = append(want, route.Method+" "+route.Path+" "+names[route.Access])
	}

	ids := map[string]bool{}

	for path, item := range ref.doc.Paths.Map() {
		for method, operation := range item.Operations() {
			access, _ := operation.Extensions["x-almagest-access"].(string)
			got = append(got, method+" "+path+" "+access)
			open := operation.Security != nil && len(*operation.Security) == 0

			if open != (access == "Public") {
				t.Errorf("%s %s is %s, but its security says something else", method, path, access)
			}

			if operation.OperationID == "" || ids[operation.OperationID] || operation.Summary == "" {
				t.Errorf("%s %s needs an own operationId and a summary", method, path)
			}

			ids[operation.OperationID] = true

			if access != "Public" && (operation.Responses.Status(401) == nil || operation.Responses.Status(403) == nil) {
				t.Errorf("%s %s does not say what a stranger gets", method, path)
			}
		}
	}

	slices.Sort(want)
	slices.Sort(got)

	for _, line := range want {
		if !slices.Contains(got, line) {
			t.Errorf("only in the server: %s", line)
		}
	}

	for _, line := range got {
		if !slices.Contains(want, line) {
			t.Errorf("only in the reference: %s", line)
		}
	}
}

// TestReferenceHasAllProblems: every mistake of the server is in the list, and nothing else.
func TestReferenceHasAllProblems(t *testing.T) {
	ref := loadReference()
	storeOK(t, ref.err)
	source, err := os.ReadFile("../internal/api/problem.go")
	storeOK(t, err)
	var want, got []string

	// Each line of the list reads: badLabel = newProblem(422, "bad-label", ...
	for _, line := range strings.Split(string(source), "\n") {
		if _, rest, found := strings.Cut(line, "= newProblem("); found {
			want = append(want, "urn:almagest:problem:"+strings.Split(rest, `"`)[1])
		}
	}

	for _, value := range ref.doc.Components.Schemas["Problem"].Value.Properties["type"].Value.Enum {
		got = append(got, value.(string))
	}

	slices.Sort(want)
	slices.Sort(got)
	storeWant(t, got, want)
}

func TestReferenceIsServed(t *testing.T) {
	a := newSignInTest(t)
	bearer, _ := a.token(t, "Anna", "phone")
	w := a.send("GET", "/api/v1/openapi.yaml", "", "Authorization", bearer)
	file, err := os.ReadFile(referenceFile)
	storeOK(t, err)

	if w.Code != 200 || w.Header().Get("Content-Type") != "application/yaml" || !bytes.Equal(w.Body.Bytes(), file) {
		t.Errorf("the reference = %d %v with %d bytes, want the file with %d", w.Code, w.Header(), w.Body.Len(), len(file))
	}
}
