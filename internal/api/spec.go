package api

import "encoding/json"

// Spec emits deterministic OpenAPI 3.1 from the dispatch registry. Schemas
// describe public DTOs, not internal content package representations.
func Spec() ([]byte, error) {
	ops := operations()
	if err := validateOperations(ops); err != nil {
		return nil, err
	}
	ref := func(name string) map[string]any { return map[string]any{"$ref": "#/components/schemas/" + name} }
	str := map[string]any{"type": "string"}
	integer := map[string]any{"type": "integer"}
	object := func(required []string, properties map[string]any) map[string]any {
		return map[string]any{"type": "object", "required": required, "properties": properties, "additionalProperties": false}
	}
	schemas := map[string]any{
		"Article": object([]string{"id", "locale", "title", "url"}, map[string]any{"id": str, "locale": str, "title": str, "description": str, "author": str, "url": str, "publishedAt": map[string]any{"type": "string", "format": "date-time"}}),
		"Locale":  object([]string{"code", "name", "direction"}, map[string]any{"code": str, "name": str, "direction": str}),
		"Locales": map[string]any{"type": "array", "items": ref("Locale")},
		"Page":    object([]string{"items", "limit", "offset"}, map[string]any{"items": map[string]any{"type": "array", "items": ref("Article")}, "limit": integer, "offset": integer, "next": str}),
		"Problem": object([]string{"type", "title", "status"}, map[string]any{"type": str, "title": str, "status": integer, "detail": str}),
	}
	response := func(description, kind string, schema any) map[string]any {
		return map[string]any{"description": description, "content": map[string]any{kind: map[string]any{"schema": schema}}}
	}
	paths := map[string]any{}
	for _, op := range ops {
		responses := map[string]any{"200": response("Success", "application/json", ref(op.response)),
			"406": map[string]any{"description": "Identity encoding not acceptable; empty body"}}
		for code, desc := range map[string]string{"400": "Invalid input", "404": "Not found", "405": "Method not allowed", "414": "Request target too long", "500": "Internal error", "503": "Overloaded"} {
			responses[code] = response(desc, "application/problem+json", ref("Problem"))
		}
		get := map[string]any{"operationId": op.id, "summary": op.summary, "responses": responses}
		if len(op.params) > 0 {
			get["parameters"] = op.params
		}
		headResponses := map[string]any{}
		for code, v := range responses {
			headResponses[code] = map[string]any{"description": v.(map[string]any)["description"]}
		}
		head := map[string]any{"operationId": op.id + "Head", "summary": op.summary + " (headers only)", "responses": headResponses}
		if len(op.params) > 0 {
			head["parameters"] = op.params
		}
		paths[op.path] = map[string]any{"get": get, "head": head}
	}
	return json.MarshalIndent(map[string]any{"openapi": "3.1.0", "info": map[string]any{"title": "Native engine content API", "version": "1.0.0", "description": "Opt-in read-only metadata API. Results reflect current publication time; offset pages may change across publication transitions. No credentials required for public content."}, "servers": []map[string]string{{"url": "/api/v1", "description": "Standard"}, {"url": "/private/api/v1", "description": "Private"}, {"url": "/strict/api/v1", "description": "Strict"}}, "paths": paths, "components": map[string]any{"schemas": schemas}}, "", "  ")
}
