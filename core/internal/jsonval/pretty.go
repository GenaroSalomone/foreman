package jsonval

import "strings"

// WritePretty is jq's default layout: two spaces, `"k": v`, and `[]` / `{}` for an empty one. A number keeps the text
// it was read with: the files written this way are a person's, and 1e2 rewritten as 1E+2 is an edit they did not make.
func WritePretty(v *Jval, sb *strings.Builder, depth int) {
	pad := strings.Repeat("  ", depth+1)
	switch {
	case v.Kind == VArr && len(v.Arr) > 0:
		sb.WriteString("[\n")
		for i, e := range v.Arr {
			sb.WriteString(pad)
			WritePretty(e, sb, depth+1)
			if i < len(v.Arr)-1 {
				sb.WriteByte(',')
			}
			sb.WriteByte('\n')
		}
		sb.WriteString(strings.Repeat("  ", depth) + "]")
	case v.Kind == VObj && len(v.Obj) > 0:
		sb.WriteString("{\n")
		for i, m := range v.Obj {
			sb.WriteString(pad)
			WriteJSONString(sb, m.K)
			sb.WriteString(": ")
			WritePretty(m.V, sb, depth+1)
			if i < len(v.Obj)-1 {
				sb.WriteByte(',')
			}
			sb.WriteByte('\n')
		}
		sb.WriteString(strings.Repeat("  ", depth) + "}")
	case v.Kind == VNum:
		sb.WriteString(v.S)
	default:
		v.Write(sb)
	}
}
