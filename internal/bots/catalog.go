package bots

// Choice is something configured that a record may name.
type Choice struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Catalog is what is configured right now. It holds names and descriptions
// only. Tools are TARS's own tools under their TARS names; a tool that comes
// from an MCP server is reached by naming the server.
type Catalog struct {
	Skills     []Choice `json:"skills"`
	Tools      []Choice `json:"tools"`
	MCPServers []Choice `json:"mcp_servers"`
}

// Missing is the names a record uses that are not configured.
type Missing struct {
	Skills     []string `json:"skills,omitempty"`
	Tools      []string `json:"tools,omitempty"`
	MCPServers []string `json:"mcp_servers,omitempty"`
}

func (m Missing) IsZero() bool { return len(m.Skills)+len(m.Tools)+len(m.MCPServers) == 0 }

// field is the first field with a missing name.
func (m Missing) field() string {
	switch {
	case len(m.Skills) > 0:
		return "skills"
	case len(m.Tools) > 0:
		return "tools"
	case len(m.MCPServers) > 0:
		return "mcp_servers"
	default:
		return ""
	}
}

// err is nil when nothing is missing.
func (m Missing) err() error {
	if m.IsZero() {
		return nil
	}
	return &Error{Code: CodeMissingNames, Field: m.field()}
}

// Missing compares names exactly, case included.
func (c Catalog) Missing(r Record) Missing {
	return Missing{
		Skills:     notIn(r.Skills, c.Skills),
		Tools:      notIn(r.Tools, c.Tools),
		MCPServers: notIn(r.MCPServers, c.MCPServers),
	}
}

func notIn(list List, choices []Choice) []string {
	known := map[string]bool{}
	for _, choice := range choices {
		known[choice.Name] = true
	}
	var missing []string
	for _, name := range list.names {
		if !known[name] {
			missing = append(missing, name)
		}
	}
	return missing
}
