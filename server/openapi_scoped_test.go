package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/coreydaley/messagepit/config"
	"github.com/goccy/go-yaml"
	"github.com/gorilla/mux"
)

type openAPIParameter struct {
	Ref      string `json:"$ref"`
	Name     string `json:"name"`
	In       string `json:"in"`
	Required bool   `json:"required"`
}

// The YAML overlay is an input to `make swagger`; its scoped contracts must
// survive regeneration of the published JSON document.
func TestScopedOpenAPIRegenerationInput(t *testing.T) {
	input, err := os.ReadFile("apiv1/swagger-config.yml")
	if err != nil {
		t.Fatal(err)
	}
	inputJSON, err := yaml.YAMLToJSON(input)
	if err != nil {
		t.Fatalf("invalid Swagger regeneration input: %v", err)
	}
	publishedJSON, err := os.ReadFile("ui/api/v1/swagger.json")
	if err != nil {
		t.Fatal(err)
	}
	var source, published map[string]any
	if err := json.Unmarshal(inputJSON, &source); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(publishedJSON, &published); err != nil {
		t.Fatal(err)
	}
	if _, ok := source["schemes"]; ok {
		t.Error("regeneration input must inherit the documentation origin's scheme")
	}
	for _, key := range []string{"info", "tags"} {
		if !reflect.DeepEqual(source[key], published[key]) {
			t.Errorf("regeneration input and published document differ in %s", key)
		}
	}
	for _, section := range []string{"paths", "parameters", "definitions", "responses"} {
		inputEntries, ok := source[section].(map[string]any)
		if !ok || len(inputEntries) == 0 {
			t.Errorf("regeneration input has no %s", section)
			continue
		}
		publishedEntries, ok := published[section].(map[string]any)
		if !ok {
			t.Errorf("published document has no %s", section)
			continue
		}
		for name, value := range inputEntries {
			// OpenAPI defaults an omitted optional parameter's required flag to false.
			if !reflect.DeepEqual(normalizeOpenAPIOptional(value), normalizeOpenAPIOptional(publishedEntries[name])) {
				t.Errorf("regeneration input and published document differ in %s %s", section, name)
			}
		}
	}
}

func normalizeOpenAPIOptional(value any) any {
	switch item := value.(type) {
	case map[string]any:
		if required, ok := item["required"].(bool); ok && !required {
			delete(item, "required")
		}
		for _, child := range item {
			normalizeOpenAPIOptional(child)
		}
	case []any:
		for _, child := range item {
			normalizeOpenAPIOptional(child)
		}
	}
	return value
}

func TestOpenAPIDocumentsScopedWorkflows(t *testing.T) {
	oldRoot := config.Webroot
	t.Cleanup(func() { config.Webroot = oldRoot })
	for _, root := range []string{"/", "/sandbox/"} {
		t.Run(root, func(t *testing.T) {
			config.Webroot = root
			w := httptest.NewRecorder()
			swaggerBasePath(w, httptest.NewRequest(http.MethodGet, root+"api/v1/swagger.json", nil))
			var spec struct {
				Swagger  string   `json:"swagger"`
				BasePath string   `json:"basePath"`
				Schemes  []string `json:"schemes"`
				Info     struct {
					Description string `json:"description"`
				} `json:"info"`
				Parameters  map[string]openAPIParameter `json:"parameters"`
				Definitions map[string]struct {
					Properties map[string]struct {
						Type string `json:"type"`
					} `json:"properties"`
				} `json:"definitions"`
				Paths map[string]map[string]struct {
					Summary    string                     `json:"summary"`
					Schemes    []string                   `json:"schemes"`
					Parameters []openAPIParameter         `json:"parameters"`
					Responses  map[string]json.RawMessage `json:"responses"`
				} `json:"paths"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &spec); err != nil {
				t.Fatalf("invalid OpenAPI document: %v", err)
			}
			if spec.Swagger != "2.0" || spec.BasePath != strings.TrimRight(root, "/") {
				t.Fatalf("unexpected version or webroot: %q %q", spec.Swagger, spec.BasePath)
			}
			if len(spec.Schemes) != 0 {
				t.Error("document forces a transport instead of using its own origin")
			}
			if spec.Definitions["WebhookRequest"].Properties["BodyIsUTF8"].Type != "boolean" {
				t.Error("webhook detail schema lacks its UTF-8 status")
			}
			for _, field := range []string{"Authority", "EscapedPath"} {
				if spec.Definitions["WebhookRequest"].Properties[field].Type != "string" {
					t.Errorf("webhook detail schema lacks %s", field)
				}
			}
			for _, definition := range []string{"SMSMessage", "SMSMessageSummary"} {
				if spec.Definitions[definition].Properties["Direction"].Type != "string" {
					t.Errorf("%s does not document its message direction", definition)
				}
				if spec.Definitions[definition].Properties["ForcedMMS"].Type != "boolean" {
					t.Errorf("%s does not document its requested MMS simulation", definition)
				}
			}
			if spec.Definitions["Message"].Properties["EmailStream"].Type != "string" {
				t.Error("email detail schema lacks its local outgoing stream")
			}
			if spec.Definitions["Message"].Properties["CaptureMetadata"].Type != "object" {
				t.Error("email detail schema lacks application capture metadata")
			}
			if spec.Definitions["Message"].Properties["CaptureMetadataUnavailable"].Type != "boolean" {
				t.Error("email detail schema lacks metadata availability status")
			}
			if spec.Definitions["Message"].Properties["CaptureTagsUnavailable"].Type != "boolean" {
				t.Error("email detail schema lacks tag availability status")
			}
			if _, ok := spec.Definitions["Message"].Properties["DeliverySecurity"]; !ok || spec.Definitions["Message"].Properties["DeliverySecurityUnavailable"].Type != "boolean" {
				t.Error("email detail schema lacks requested delivery security status")
			}
			for _, field := range []string{"require_tls", "skip_tls_verification", "dkim"} {
				if spec.Definitions["EmailDeliverySecurity"].Properties[field].Type != "boolean" {
					t.Errorf("delivery security schema lacks %s", field)
				}
			}
			imageReport := spec.Definitions["DevLabImageAlternatives"].Properties
			if imageReport["images"].Type != "integer" || imageReport["missing_alt"].Type != "array" || imageReport["empty_alt"].Type != "array" || imageReport["truncated"].Type != "boolean" {
				t.Error("image inspection report lacks its count, positions or truncation status")
			}
			if spec.Definitions["WebhookRequestSummary"].Properties["SnippetIsUTF8"].Type != "boolean" {
				t.Error("webhook summary schema lacks its UTF-8 status")
			}
			if spec.Definitions["DevLabHTTPMockFixture"].Properties["rules"].Type != "array" {
				t.Error("mock fixture does not document its rules")
			}
			if spec.Definitions["DevLabEmailTemplate"].Properties["revision"].Type != "integer" || spec.Definitions["DevLabEmailTemplateDraftPreview"].Properties["data"].Type != "object" {
				t.Error("email template documentation omits its revision or preview data")
			}
			for _, definition := range []string{"DevLabEmailTemplateInput", "DevLabEmailTemplate"} {
				if spec.Definitions[definition].Properties["reference"].Type != "string" {
					t.Errorf("%s does not document its application reference", definition)
				}
				if spec.Definitions[definition].Properties["kind"].Type != "string" || spec.Definitions[definition].Properties["layout_id"].Type != "string" {
					t.Errorf("%s does not document shared layouts", definition)
				}
			}
			if spec.Definitions["DevLabEmailTemplatePreview"].Properties["revision"].Type != "integer" {
				t.Error("saved template preview does not document historical revision selection")
			}
			for _, definition := range []string{"DevLabHTTPMock", "DevLabHTTPMockInput"} {
				if spec.Definitions[definition].Properties["headers"].Type != "array" {
					t.Errorf("%s does not document response headers", definition)
				}
			}
			for _, definition := range []string{"DevLabCaptureList", "DevLabMatches"} {
				if spec.Definitions[definition].Properties["next_cursor"].Type != "string" {
					t.Errorf("%s does not document its continuation cursor", definition)
				}
			}
			cursorDocumented := false
			for _, parameter := range spec.Paths["/api/v1/environments/{env}/{kind}"]["get"].Parameters {
				if parameter.Name == "cursor" && parameter.In == "query" && !parameter.Required {
					cursorDocumented = true
				}
			}
			if !cursorDocumented {
				t.Error("scoped capture list lacks its optional cursor parameter")
			}
			if !strings.Contains(strings.ToLower(spec.Info.Description), "open workspace") || !strings.Contains(strings.ToLower(spec.Info.Description), "local account") {
				t.Error("document does not explain the supported authentication modes")
			}
			want := map[string]map[string]string{
				"/api/v1/environments/{env}/scheduled-emails":                                {"get": "200"},
				"/api/v1/environments/{env}/scheduled-email-batches/{batch}":                 {"patch": "204"},
				"/api/v1/scheduled-emails":                                                   {"get": "200"},
				"/api/v1/scheduled-email-batches/{batch}":                                    {"patch": "204"},
				"/api/v1/environments/{env}/sms/{record}/simulate-status":                    {"post": "202"},
				"/api/v1/environments/{env}/sms/{record}/callback":                           {"get": "200"},
				"/api/v1/environments/{env}/messages/{record}/simulate-events":               {"post": "202"},
				"/api/v1/environments/{env}/sms/incoming":                                    {"post": "202"},
				"/api/v1/environments/{env}/messages/{record}/incoming":                      {"post": "202"},
				"/api/v1/environments/{env}/email-streams":                                   {"get": "200", "post": "201"},
				"/api/v1/environments/{env}/email-streams/{stream}":                          {"put": "200"},
				"/api/v1/environments/{env}/email-suppressions":                              {"get": "200", "post": "204", "delete": "204"},
				"/api/v1/environments/{env}/email-templates":                                 {"get": "200", "post": "201"},
				"/api/v1/environments/{env}/email-templates/preview":                         {"post": "200"},
				"/api/v1/environments/{env}/email-templates/{template}":                      {"get": "200", "put": "200", "delete": "204"},
				"/api/v1/environments/{env}/email-templates/{template}/revisions":            {"get": "200"},
				"/api/v1/environments/{env}/email-templates/{template}/revisions/{revision}": {"get": "200"},
				"/api/v1/environments/{env}/email-templates/{template}/preview":              {"post": "200"},
				"/api/v1/environments/{env}/messages/{record}/tags":                          {"post": "200", "delete": "200"},
				"/api/v1/environments/{env}/messages-by-tag":                                 {"get": "200"},
				"/api/v1/environments/{env}/mock-rules":                                      {"get": "200", "post": "201"},
				"/api/v1/environments/{env}/mock-rules/fixture":                              {"get": "200", "post": "201"},
				"/api/v1/environments/{env}/mock-rules/{rule}":                               {"put": "200", "delete": "204"},
				"/api/v1/groups":                                                 {"get": "200", "post": "201"},
				"/api/v1/groups/{id}/projects":                                   {"get": "200", "post": "201"},
				"/api/v1/projects/{id}/environments":                             {"get": "200", "post": "201"},
				"/api/v1/environments/{env}/{kind}":                              {"get": "200"},
				"/api/v1/environments/{env}/{kind}/{record}":                     {"get": "200", "delete": "204"},
				"/api/v1/environments/{env}/messages/{record}/links":             {"get": "200"},
				"/api/v1/environments/{env}/webhooks/{record}/body":              {"get": "200"},
				"/api/v1/environments/{env}/webhooks/{record}/assert-json":       {"post": "200"},
				"/api/v1/environments/{env}/webhooks/{record}/assert-header":     {"post": "200"},
				"/api/v1/webhook/{id}/body":                                      {"get": "200"},
				"/api/v1/environments/{env}/{kind}/{record}/otp":                 {"get": "200"},
				"/api/v1/environments/{env}/correlations/{correlation}":          {"get": "200"},
				"/api/v1/environments/{env}/correlations/{correlation}/timeline": {"get": "200"},
				"/api/v1/environments/{env}/correlations/{correlation}/otp":      {"get": "200"},
				"/api/v1/environments/{env}/search":                              {"get": "200"},
				"/api/v1/environments/{env}/tokens":                              {"get": "200", "post": "201"},
				"/api/v1/environments/{env}/tokens/{token}":                      {"delete": "204"},
				"/api/v1/ai/providers":                                           {"get": "200", "put": "200"},
				"/api/v1/environments/{env}/ai":                                  {"get": "200"},
				"/api/v1/environments/{env}/{kind}/{record}/summary":             {"post": "200"},
				"/api/v1/environments/{env}/{kind}/{record}/test-ideas":          {"post": "200"},
			}
			want["/api/v1/environments/{env}/messages/{record}/image-alternatives"] = map[string]string{"get": "200"}
			want["/api/v1/message/{id}/image-alternatives"] = map[string]string{"get": "200"}
			router := apiRoutes()
			placeholders := regexp.MustCompile(`\{([^{}]+)\}`)
			for path, methods := range want {
				for method, success := range methods {
					op, ok := spec.Paths[path][method]
					if !ok || op.Summary == "" || op.Responses[success] == nil {
						t.Errorf("missing scoped contract for %s %s", strings.ToUpper(method), path)
						continue
					}
					pathParameters := make(map[string]bool)
					for _, parameter := range op.Parameters {
						if parameter.Ref != "" {
							name, ok := strings.CutPrefix(parameter.Ref, "#/parameters/")
							if !ok {
								t.Errorf("unexpected parameter reference %q", parameter.Ref)
								continue
							}
							parameter = spec.Parameters[name]
						}
						if parameter.In == "path" {
							pathParameters[parameter.Name] = parameter.Required
						}
					}
					for _, match := range placeholders.FindAllStringSubmatch(path, -1) {
						if !pathParameters[match[1]] {
							t.Errorf("%s %s lacks required path parameter %q", strings.ToUpper(method), path, match[1])
						}
					}
					concrete := strings.NewReplacer("{env}", "env", "{id}", "id", "{kind}", "messages", "{record}", "record", "{correlation}", "run", "{token}", "token", "{batch}", "batch", "{stream}", "outbound").Replace(path)
					request := httptest.NewRequest(strings.ToUpper(method), root+strings.TrimPrefix(concrete, "/"), nil)
					var match mux.RouteMatch
					if !router.Match(request, &match) {
						t.Errorf("documented route is not registered: %s %s", strings.ToUpper(method), path)
					}
				}
			}
			for _, path := range []string{
				"/api/v1/environments/{env}/{kind}",
				"/api/v1/environments/{env}/{kind}/{record}",
				"/api/v1/environments/{env}/search",
			} {
				if spec.Paths[path]["get"].Responses["500"] == nil {
					t.Errorf("GET %s does not document unreadable capture failures", path)
				}
			}
			for _, path := range []string{"/api/v1/environments/{env}/messages/{record}/image-alternatives", "/api/v1/message/{id}/image-alternatives"} {
				op := spec.Paths[path]["get"]
				var response struct {
					Schema struct {
						Ref string `json:"$ref"`
					} `json:"schema"`
				}
				var busy struct {
					Headers map[string]struct {
						Type string `json:"type"`
					} `json:"headers"`
				}
				if err := json.Unmarshal(op.Responses["200"], &response); err != nil || response.Schema.Ref != "#/definitions/DevLabImageAlternatives" {
					t.Errorf("GET %s lacks its image report schema", path)
				}
				if err := json.Unmarshal(op.Responses["503"], &busy); err != nil || busy.Headers["Retry-After"].Type != "string" {
					t.Errorf("GET %s lacks the retryable busy response header", path)
				}
			}
			for path, methods := range spec.Paths {
				for method, op := range methods {
					if len(op.Schemes) != 0 {
						t.Errorf("%s %s forces a transport instead of using its own origin", strings.ToUpper(method), path)
					}
				}
			}
		})
	}
}
