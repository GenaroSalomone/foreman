package setup

import (
	"errors"
	"io/fs"

	"hwcore/internal/jsonval"
	"hwcore/internal/lanes"
)

// readDoc is readJSON where a file that is not there is nil, not an error.
func readDoc(path string) (*jsonval.Jval, error) {
	doc, err := readJSON(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return doc, err
}

// jstr is the text of a member, "" when it is absent.
func jstr(v *jsonval.Jval, k string) string { return lanes.OrDefault(lanes.Field(v, k), "") }

func jmembers(v *jsonval.Jval) []jsonval.Member {
	if v == nil {
		return nil
	}
	return v.Obj
}

func jitems(v *jsonval.Jval) []*jsonval.Jval {
	if v == nil {
		return nil
	}
	return v.Arr
}

func jstrings(v *jsonval.Jval) (out []string) {
	for _, e := range jitems(v) {
		out = append(out, e.Raw())
	}
	return out
}

func jarray(s ...string) *jsonval.Jval {
	a := &jsonval.Jval{Kind: jsonval.VArr}
	for _, x := range s {
		a.Arr = append(a.Arr, jsonval.Jstr(x))
	}
	return a
}

// jobject takes key, value pairs; a string value is a JSON string.
func jobject(kv ...any) *jsonval.Jval {
	o := &jsonval.Jval{Kind: jsonval.VObj}
	for i := 0; i < len(kv); i += 2 {
		v, ok := kv[i+1].(*jsonval.Jval)
		if !ok {
			v = jsonval.Jstr(kv[i+1].(string))
		}
		o.Obj = append(o.Obj, jsonval.Member{K: kv[i].(string), V: v})
	}
	return o
}

// jdefault is Python's setdefault.
func jdefault(o *jsonval.Jval, k string, v *jsonval.Jval) *jsonval.Jval {
	if have := member(o, k); have != nil {
		return have
	}
	o.Obj = append(o.Obj, jsonval.Member{K: k, V: v})
	return v
}
