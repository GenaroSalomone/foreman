package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"hwcore/internal/jsonval"
)

// MergeAgy plans foreman's label proxy in agy's global mcp_config.json: agy reads a plugin's MCP servers only once its
// login is read. Another server there is never touched: an err, or in the checkout being installed from (ownCheckout) a
// warning. A file that does not parse is an err in both.
func MergeAgy(config, brain, engram string, ownCheckout bool) (e *Edit, warning, err error) {
	e = &Edit{Path: config}
	bad := func(why any) error {
		return fmt.Errorf("%s is not an agy mcp_config.json this installer can merge into (%v) — fix it or move it aside, then rerun", config, why)
	}
	doc := &jsonval.Jval{Kind: jsonval.VObj}
	b, err := os.ReadFile(config)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, bad(err)
	}
	if strings.TrimSpace(string(b)) != "" {
		if doc, err = parseJSON(b); err != nil {
			return nil, nil, bad(err)
		}
		if doc.Kind != jsonval.VObj {
			return nil, nil, bad("it is not an object")
		}
	}
	servers := member(doc, "mcpServers")
	if servers == nil {
		servers = &jsonval.Jval{Kind: jsonval.VObj}
		set(doc, "mcpServers", servers)
	}
	if servers.Kind != jsonval.VObj {
		return nil, nil, bad("mcpServers is not an object")
	}
	proxy := brain + "/bin/engram-label-proxy"
	args := jarray("--", engram, "mcp", "--tools=agent")
	have := member(servers, "engram")
	if have == nil {
		have = &jsonval.Jval{Kind: jsonval.VObj}
		set(servers, "engram", have)
	} else if command(have) == proxy && member(have, "args") != nil && member(have, "args").ToJSON() == args.ToJSON() {
		return e, nil, nil
	} else if !strings.HasSuffix(command(have), "/bin/engram-label-proxy") { // the check of hw's own launch (t6_agy.go)
		foreign := fmt.Errorf("%s already has an engram server that is not foreman's label proxy (%s): one user, one brain — move it aside, then rerun", config, command(have))
		if ownCheckout {
			e.Found = Foreign
			return e, foreign, nil
		}
		return nil, nil, foreign
	}
	set(have, "command", jsonval.Jstr(proxy)) // in place: a key the person added to our entry stays
	set(have, "args", args)
	e.data, e.Found = pretty(doc), Merged
	return e, nil, nil
}
