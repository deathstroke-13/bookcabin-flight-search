package httpapi

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// This is the small part of JSON Schema that openapi.json uses. It lets the
// tests check real traffic against the published document, so the two cannot
// drift apart.

type schema struct {
	Ref                  string             `json:"$ref"`
	Type                 string             `json:"type"`
	Nullable             bool               `json:"nullable"`
	Required             []string           `json:"required"`
	Properties           map[string]*schema `json:"properties"`
	AdditionalProperties *bool              `json:"additionalProperties"`
	Items                *schema            `json:"items"`
	Enum                 []string           `json:"enum"`
}

type media struct {
	Content map[string]struct {
		Schema   schema `json:"schema"`
		Examples map[string]struct {
			Value json.RawMessage `json:"value"`
		} `json:"examples"`
	} `json:"content"`
}

type document struct {
	Paths map[string]map[string]struct {
		RequestBody media            `json:"requestBody"`
		Responses   map[string]media `json:"responses"`
	} `json:"paths"`
	Components struct {
		Schemas map[string]*schema `json:"schemas"`
	} `json:"components"`
}

func loadSpec() (document, error) {
	var d document
	return d, json.Unmarshal(openAPISpec, &d)
}

// check returns the ways in which body violates s.
func (d document) check(s *schema, body []byte) []string {
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return []string{err.Error()}
	}
	return d.validate(s, v, "$")
}

func (d document) validate(s *schema, v any, path string) (errs []string) {
	if s.Ref != "" {
		target := d.Components.Schemas[strings.TrimPrefix(s.Ref, "#/components/schemas/")]
		if target == nil {
			return []string{path + ": unresolved " + s.Ref}
		}
		return d.validate(target, v, path)
	}
	if v == nil {
		if !s.Nullable {
			errs = append(errs, path+": is null")
		}
		return errs
	}
	mismatch := []string{fmt.Sprintf("%s: %v is not of type %s", path, v, s.Type)}
	switch s.Type {
	case "object":
		obj, ok := v.(map[string]any)
		if !ok {
			return mismatch
		}
		for _, name := range s.Required {
			if _, ok := obj[name]; !ok {
				errs = append(errs, path+"."+name+": is missing")
			}
		}
		for name, value := range obj {
			if prop := s.Properties[name]; prop != nil {
				errs = append(errs, d.validate(prop, value, path+"."+name)...)
			} else if s.AdditionalProperties != nil && !*s.AdditionalProperties {
				errs = append(errs, path+"."+name+": is not documented")
			}
		}
	case "array":
		list, ok := v.([]any)
		if !ok {
			return mismatch
		}
		for i, item := range list {
			errs = append(errs, d.validate(s.Items, item, fmt.Sprintf("%s[%d]", path, i))...)
		}
	case "string":
		str, ok := v.(string)
		if !ok || (len(s.Enum) > 0 && !slices.Contains(s.Enum, str)) {
			return mismatch
		}
	case "integer", "number":
		n, ok := v.(float64)
		if !ok || (s.Type == "integer" && n != float64(int64(n))) {
			return mismatch
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			return mismatch
		}
	}
	return errs
}
