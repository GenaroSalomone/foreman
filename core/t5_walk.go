package main

import (
	"hwcore/internal/jsonval"
	"hwcore/internal/lanes"
)

// Small readers the dispatch, the reuse route and `hw revive` share. They lived beside gentle's home checks until
// gentle-ai left hw; nothing about them was gentle's.

// rtJqWalk walks .a.b[0].c: a string is a key, an int an index. null indexes to null; a value that cannot be
// indexed that way is an error, and the text is jq's.
func rtJqWalk(v *jsonval.Jval, steps []any) (*jsonval.Jval, string) {
	cur := v
	for _, s := range steps {
		switch x := s.(type) {
		case string:
			n, ok := cur.Get(x)
			if !ok {
				return nil, "Cannot index " + lanes.KindName(cur) + " with string " + jsonval.Jstr(x).ToJSON()
			}
			cur = n
		case int:
			switch cur.Kind {
			case jsonval.VNull:
				cur = jsonval.Jnull
			case jsonval.VArr:
				if x < len(cur.Arr) {
					cur = cur.Arr[x]
				} else {
					cur = jsonval.Jnull
				}
			default:
				return nil, "Cannot index " + lanes.KindName(cur) + " with number"
			}
		}
	}
	return cur, ""
}

// rtJqSteps is rtJqWalk without jq's error text: whether the walk held.
func rtJqSteps(v *jsonval.Jval, steps []any) (*jsonval.Jval, bool) {
	cur, msg := rtJqWalk(v, steps)
	return cur, msg == ""
}
