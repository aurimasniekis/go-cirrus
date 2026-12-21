package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/aurimasniekis/go-x/mcpserver"
	"github.com/google/jsonschema-go/jsonschema"
)

// mcpserver v0.2 hands a tool with a request body one "body" argument
// ({"body": {"location": "home"}}), which agents often get wrong. The
// shim below lifts the body's properties to top-level arguments. It is to
// go once mcpserver can flatten an object request body into top-level
// tool arguments itself.

// argHeader prefixes the headers that carry lifted body arguments from the
// MCP dispatcher to the agent API, numbered by property.
const argHeader = "X-Cirrus-Arg-"

// flatArgs is how one tool's lifted arguments become a body again.
type flatArgs struct {
	names   []string // property names, by header number
	strings []bool   // whether each is a string (sent as text, not JSON)
}

// flattenTools lifts the properties of each tool's JSON body to top-level
// arguments, so agents call get_current_weather with {"location":"home"}
// rather than {"body":{"location":"home"}}. mcpserver (v0.2) sends a body
// only from a "body" argument, so each lifted argument travels as a
// numbered header, and unflatten (in front of the in-process agent API
// only) turns them back into the JSON body the operation expects.
//
// A tool whose body is not a plain object schema is left as it is.
func flattenTools(tools []mcpserver.Tool) ([]mcpserver.Tool, map[string]flatArgs) {
	table := map[string]flatArgs{}
	out := make([]mcpserver.Tool, 0, len(tools))
	for _, t := range tools {
		body := bodySchema(t)
		if body == nil || len(t.Params) > 0 {
			out = append(out, t)
			continue
		}
		names := make([]string, 0, len(body.Properties))
		for n := range body.Properties {
			names = append(names, n)
		}
		slices.Sort(names)
		fa := flatArgs{names: names, strings: make([]bool, len(names))}
		t.Params = nil
		for i, n := range names {
			fa.strings[i] = schemaType(body.Properties[n]) == "string"
			t.Params = append(t.Params, mcpserver.Param{Name: n, In: mcpserver.InHeader, Header: argHeader + strconv.Itoa(i)})
		}
		flat := *body
		flat.Type = "object"
		flat.Defs, flat.Definitions = t.InputSchema.Defs, t.InputSchema.Definitions
		t.InputSchema, t.Body = &flat, false
		table[t.Method+" "+t.Path] = fa
		out = append(out, t)
	}
	return out, table
}

func bodySchema(t mcpserver.Tool) *jsonschema.Schema {
	if !t.Body || t.InputSchema == nil {
		return nil
	}
	b := t.InputSchema.Properties["body"]
	if b != nil && strings.HasPrefix(b.Ref, "#/$defs/") {
		b = t.InputSchema.Defs[strings.TrimPrefix(b.Ref, "#/$defs/")]
	}
	if b == nil || schemaType(b) != "object" || b.AdditionalProperties != nil && b.AdditionalProperties.Not == nil {
		return nil
	}
	return b
}

func schemaType(s *jsonschema.Schema) string {
	if s == nil {
		return ""
	}
	if s.Type != "" {
		return s.Type
	}
	for _, t := range s.Types {
		if t != "null" {
			return t
		}
	}
	return ""
}

// unflatten rebuilds the JSON body of a flattened tool call from its
// argument headers. Requests without them pass unchanged.
func unflatten(next http.Handler, prefix string, table map[string]flatArgs) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fa, ok := table[r.Method+" "+strings.TrimPrefix(r.URL.Path, prefix)]
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		body := map[string]json.RawMessage{}
		for i, n := range fa.names {
			h := argHeader + strconv.Itoa(i)
			v, present := r.Header[http.CanonicalHeaderKey(h)]
			r.Header.Del(h)
			if !present || len(v) == 0 {
				continue
			}
			if fa.strings[i] {
				b, _ := json.Marshal(v[0])
				body[n] = b
			} else {
				body[n] = json.RawMessage(v[0])
			}
		}
		b, err := json.Marshal(body)
		if err != nil {
			http.Error(w, "bad arguments", http.StatusBadRequest)
			return
		}
		r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(b)), int64(len(b))
		r.Header.Set("Content-Type", "application/json")
		next.ServeHTTP(w, r)
	})
}
