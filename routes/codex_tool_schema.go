package routes

import (
	"encoding/json"
	"regexp"
)

// An odd number of backslashes before p{ is a property escape; an even number is a literal.
var reUnicodeProperty = regexp.MustCompile(`(^|[^\\])(\\\\)*\\[pP]\{`)

// hasLookaround reports whether a pattern uses lookahead or lookbehind outside a character class.
func hasLookaround(pattern string) bool {
	inClass := false
	for i := 0; i < len(pattern); i++ {
		switch char := pattern[i]; {
		case char == '\\':
			i++
		case inClass:
			inClass = char != ']'
		case char == '[':
			inClass = true
		case char == '(' && reLookaround.MatchString(pattern[i:]):
			return true
		}
	}
	return false
}

var reLookaround = regexp.MustCompile(`^\(\?<?[=!]`)

// stripCodexSchema removes the schema constraints that make Codex reject a whole request.
// It edits the schema in place, leaving property names and literal data alone.
func stripCodexSchema(node any) {
	switch node := node.(type) {
	case []any:
		for _, entry := range node {
			stripCodexSchema(entry)
		}
	case map[string]any:
		for key, value := range node {
			switch key {
			case "uniqueItems":
				delete(node, key)
			case "pattern":
				if pattern, ok := value.(string); ok && (reUnicodeProperty.MatchString(pattern) || hasLookaround(pattern)) {
					delete(node, key)
				}
			case "properties", "$defs", "definitions":
				// These keys are names chosen by the schema's author, not keywords.
				if named, ok := value.(map[string]any); ok {
					for _, schema := range named {
						stripCodexSchema(schema)
					}
				}
			case "default", "enum", "const", "examples":
			default:
				stripCodexSchema(value)
			}
		}
	}
}

// stripCodexTools cleans the parameters of every function tool, including those in namespaces.
func stripCodexTools(value any) {
	tools, _ := value.([]any)
	for _, entry := range tools {
		tool, _ := entry.(map[string]any)
		stripCodexSchema(tool["parameters"])
		if tool["type"] == "namespace" {
			stripCodexTools(tool["tools"])
		}
	}
}

// codexParameters is stripCodexSchema for a schema that is still encoded.
func codexParameters(raw json.RawMessage) (any, error) {
	var schema any
	if err := decodeNumbers(raw, &schema); err != nil {
		return nil, err
	}
	stripCodexSchema(schema)
	return schema, nil
}
