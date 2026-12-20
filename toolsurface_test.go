package flashbrowse

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tool surface cases read spec/tool-surface.json, the file generated from
// the server itself, and make a fake server replay it, so the client is checked
// against the real published surface without a native binary.

// toolSchema is one tool's declaration.
type toolSchema struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// publishedTools reads the tool surface the spec records.
func publishedTools(t *testing.T) []toolSchema {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join(repoRoot(t), "spec", "tool-surface.json"))
	requireNoError(t, err, "read spec/tool-surface.json")
	var surface struct {
		Tools []toolSchema `json:"tools"`
	}
	requireNoError(t, json.Unmarshal(contents, &surface), "parse spec/tool-surface.json")
	if len(surface.Tools) == 0 {
		t.Fatalf("spec/tool-surface.json lists no tools")
	}
	return surface.Tools
}

// toolsFromSpec starts a fake server that replays the published surface.
func toolsFromSpec(t *testing.T) *MCPClient {
	t.Helper()
	env := isolatedEnv(t)
	env["FAKE_MCP_TOOLS"] = filepath.Join(repoRoot(t), "spec", "tool-surface.json")
	return startMCPClient(t, env, nil)
}

// TestToolSurfaceMatchesSpec is the whole-surface case: every tool the spec
// records comes back from the client with its name, description, and schema
// unchanged. It fails when the client drops, renames, or reshapes a tool.
func TestToolSurfaceMatchesSpec(t *testing.T) {
	published := publishedTools(t)
	listing, err := toolsFromSpec(t).ListTools(t.Context())
	requireNoError(t, err, "list tools")
	if len(listing.Tools) != len(published) {
		t.Fatalf("%d tools, the spec records %d", len(listing.Tools), len(published))
	}
	byName := map[string]*mcp.Tool{}
	for _, tool := range listing.Tools {
		byName[tool.Name] = tool
	}
	for _, expected := range published {
		tool, known := byName[expected.Name]
		if !known {
			t.Fatalf("the client does not return %s", expected.Name)
		}
		if tool.Description != expected.Description {
			t.Fatalf("%s description differs: %q", expected.Name, tool.Description)
		}
		actual := marshalToMap(t, tool.InputSchema)
		if !reflect.DeepEqual(actual, expected.InputSchema) {
			t.Fatalf("%s schema differs from the spec", expected.Name)
		}
	}
}

// TestToolSurfacePerTool is one case per published tool: the declaration is well
// formed and the client returns exactly that declaration.
func TestToolSurfacePerTool(t *testing.T) {
	published := publishedTools(t)
	listing, err := toolsFromSpec(t).ListTools(t.Context())
	requireNoError(t, err, "list tools")
	byName := map[string]*mcp.Tool{}
	for _, tool := range listing.Tools {
		byName[tool.Name] = tool
	}
	namePattern := regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)
	for _, expected := range published {
		t.Run(expected.Name, func(t *testing.T) {
			if !namePattern.MatchString(expected.Name) {
				t.Fatalf("%q is not a tool name", expected.Name)
			}
			if len(expected.Description) < 20 {
				t.Fatalf("%s has no usable description", expected.Name)
			}
			if expected.InputSchema["type"] != "object" {
				t.Fatalf("%s schema is not an object: %v", expected.Name, expected.InputSchema["type"])
			}
			properties, ok := expected.InputSchema["properties"].(map[string]any)
			if !ok && expected.InputSchema["properties"] != nil {
				t.Fatalf("%s declares properties that are not an object", expected.Name)
			}
			required, _ := expected.InputSchema["required"].([]any)
			for _, entry := range required {
				name, _ := entry.(string)
				if _, known := properties[name]; !known {
					t.Fatalf("%s requires %q, which it does not declare", expected.Name, name)
				}
			}
			tool, known := byName[expected.Name]
			if !known {
				t.Fatalf("the client does not return %s", expected.Name)
			}
			actualSchema := marshalToMap(t, tool.InputSchema)
			if !reflect.DeepEqual(actualSchema, expected.InputSchema) {
				t.Fatalf("%s schema changed in the round trip", expected.Name)
			}
			if tool.Description != expected.Description {
				t.Fatalf("%s description changed in the round trip", expected.Name)
			}
		})
	}
}

// TestToolArgumentRoundTrip is one case per published tool: the client can build
// a request for it, and the server receives exactly those arguments.
func TestToolArgumentRoundTrip(t *testing.T) {
	published := publishedTools(t)
	client := toolsFromSpec(t)
	for _, expected := range published {
		t.Run(expected.Name, func(t *testing.T) {
			arguments := sampleArguments(t, expected.InputSchema)
			result, err := client.CallTool(t.Context(), expected.Name, arguments)
			requireNoError(t, err, "call %s", expected.Name)
			if result.IsError {
				t.Fatalf("%s reported a tool-level failure", expected.Name)
			}
			text, ok := result.Content[0].(*mcp.TextContent)
			if !ok {
				t.Fatalf("%s returned %T, want text content", expected.Name, result.Content[0])
			}
			var received map[string]any
			requireNoError(t, json.Unmarshal([]byte(text.Text), &received), "parse the echoed arguments")
			if !reflect.DeepEqual(received, marshalToMap(t, arguments)) {
				t.Fatalf("%s received different arguments: %s", expected.Name, text.Text)
			}
		})
	}
}

// sampleArguments builds a value for every required property of a schema, so a
// request is valid enough for the server to accept.
func sampleArguments(t *testing.T, schema map[string]any) map[string]any {
	t.Helper()
	arguments := map[string]any{}
	properties, _ := schema["properties"].(map[string]any)
	required, _ := schema["required"].([]any)
	for _, entry := range required {
		name, _ := entry.(string)
		declaration, _ := properties[name].(map[string]any)
		arguments[name] = sampleValue(t, name, declaration)
	}
	return arguments
}

// sampleValue is a value of the declared type, using the first enum value when
// the schema constrains one.
func sampleValue(t *testing.T, name string, declaration map[string]any) any {
	t.Helper()
	if values, ok := declaration["enum"].([]any); ok && len(values) > 0 {
		return values[0]
	}
	kind, _ := declaration["type"].(string)
	switch kind {
	case "string":
		return "sample"
	case "integer":
		return 7
	case "number":
		return 1.5
	case "boolean":
		return true
	case "array":
		return []any{"sample"}
	case "object":
		return map[string]any{"sample": "value"}
	default:
		t.Fatalf("%s has no usable type: %v", name, declaration)
		return nil
	}
}

// marshalToMap round-trips a value through JSON, so two encodings of the same
// document compare equal.
func marshalToMap(t *testing.T, value any) map[string]any {
	t.Helper()
	encoded, err := json.Marshal(value)
	requireNoError(t, err, "marshal a tool declaration")
	var decoded map[string]any
	requireNoError(t, json.Unmarshal(encoded, &decoded), "unmarshal a tool declaration")
	return decoded
}

// TestToolNamesAreUnique fails when the published surface repeats a name, which
// would make every lookup by name ambiguous.
func TestToolNamesAreUnique(t *testing.T) {
	seen := map[string]bool{}
	var duplicates []string
	for _, tool := range publishedTools(t) {
		if seen[tool.Name] {
			duplicates = append(duplicates, tool.Name)
		}
		seen[tool.Name] = true
	}
	sort.Strings(duplicates)
	if len(duplicates) != 0 {
		t.Fatalf("the published surface repeats %v", duplicates)
	}
}
