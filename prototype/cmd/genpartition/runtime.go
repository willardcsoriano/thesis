package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
)

// runtimeRequest is what the runtime sends for a task's next step, apart from the
// task itself.
type runtimeRequest struct {
	system    string
	format    any
	maxTokens int
}

// readRuntime takes the system prompt, reply format and token cap from the
// runtime's source, which is package main and so cannot be imported. A copy here
// went stale once; this stops instead.
func readRuntime(path string) (runtimeRequest, error) {
	var r runtimeRequest
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return r, err
	}
	declared := map[string]ast.Expr{}
	for _, decl := range file.Decls {
		g, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range g.Specs {
			if v, ok := spec.(*ast.ValueSpec); ok && len(v.Names) == len(v.Values) {
				for i, n := range v.Names {
					declared[n.Name] = v.Values[i]
				}
			}
		}
	}
	got := map[string]any{}
	for _, name := range []string{"loopSystemPrompt", "stepFormat", "maxStepTokens"} {
		e, ok := declared[name]
		if !ok {
			return r, fmt.Errorf("%s: no declaration of %s", path, name)
		}
		if got[name], err = literal(e); err != nil {
			return r, fmt.Errorf("%s: %s: %w", path, name, err)
		}
	}
	var isText, isCount bool
	r.system, isText = got["loopSystemPrompt"].(string)
	r.maxTokens, isCount = got["maxStepTokens"].(int)
	r.format = got["stepFormat"]
	if !isText || !isCount {
		return r, fmt.Errorf("%s: loopSystemPrompt or maxStepTokens has an unexpected type", path)
	}
	return r, nil
}

// literal evaluates the kinds of literal those three are written with, and
// refuses anything else.
func literal(e ast.Expr) (any, error) {
	switch v := e.(type) {
	case *ast.BasicLit:
		switch v.Kind {
		case token.STRING:
			return strconv.Unquote(v.Value)
		case token.INT:
			return strconv.Atoi(v.Value)
		}
	case *ast.CompositeLit:
		object, list := map[string]any{}, []any{}
		for _, el := range v.Elts {
			kv, keyed := el.(*ast.KeyValueExpr)
			if !keyed {
				item, err := literal(el)
				if err != nil {
					return nil, err
				}
				list = append(list, item)
				continue
			}
			key, err := literal(kv.Key)
			if err != nil {
				return nil, err
			}
			name, ok := key.(string)
			if !ok {
				return nil, fmt.Errorf("a key that is not a string")
			}
			if object[name], err = literal(kv.Value); err != nil {
				return nil, err
			}
		}
		if len(list) > 0 && len(object) == 0 {
			return list, nil
		}
		if len(object) > 0 && len(list) == 0 {
			return object, nil
		}
		return nil, fmt.Errorf("an empty or mixed composite literal")
	}
	return nil, fmt.Errorf("an expression that is not a literal")
}
